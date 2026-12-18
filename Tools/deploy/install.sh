#!/usr/bin/env bash
# Run as root in a private staging directory on an Ubuntu host dedicated to this relay.
# The release directory contains relay, stun, SHA256SUMS and the files from Tools/deploy.
set -euo pipefail
umask 077
cd "$(dirname "$0")"
ip=$(python3 -c 'import ipaddress,sys; print(ipaddress.IPv4Address(sys.argv[1]))' "${1:?supply the public IPv4 address}")
test "$(id -u)" -eq 0
home=/opt/spark-sharkode
acme="$home/certbot/bin/certbot"
conf=/etc/nginx/sites-available/spark-sharkode
link=/etc/nginx/sites-enabled/spark-sharkode
test -x "$acme"
sha256sum -c SHA256SUMS
test -s /etc/spark-sharkode/relay.env
grep -Fxq "SPARK_SHARKODE_PUBLIC_URL=https://$ip" /etc/spark-sharkode/relay.env
install -d -m 0755 /var/lib/spark-acme/.well-known/acme-challenge "$home"
render() {
  local file="$conf.new"
  sed "s/@IP@/$ip/g" "$@" > "$file"
  if [[ -e "$conf" ]]; then cp -p "$conf" "$conf.previous"; fi
  mv "$file" "$conf"
  [[ -L "$link" ]] || ln -s "$conf" "$link"
  if ! nginx -t; then
    if [[ -f "$conf.previous" ]]; then mv "$conf.previous" "$conf"; else rm -f "$link" "$conf"; fi
    return 1
  fi
  systemctl reload nginx
}
if [[ ! -s /etc/letsencrypt/live/spark-sharkode/fullchain.pem ]]; then
  render http.conf
  challenge=$(mktemp /var/lib/spark-acme/.well-known/acme-challenge/spark-XXXXXXXX)
  trap 'rm -f "$challenge"' EXIT
  echo checked > "$challenge"
  chmod 644 "$challenge"
  curl -fsS --retry 4 --retry-all-errors --max-time 5 -H "Host: $ip" \
    "http://127.0.0.1/.well-known/acme-challenge/${challenge##*/}" | grep -qx checked
  "$acme" certonly --non-interactive --agree-tos --register-unsafely-without-email \
    --preferred-profile shortlived --cert-name spark-sharkode --ip-address "$ip" \
    --webroot --webroot-path /var/lib/spark-acme
fi
openssl x509 -in /etc/letsencrypt/live/spark-sharkode/fullchain.pem -noout -checkip "$ip" -dates
if ! id spark-sharkode >/dev/null 2>&1; then
  useradd --system --user-group --home-dir /var/lib/spark-sharkode --no-create-home --shell /usr/sbin/nologin spark-sharkode
fi
for unit in spark-sharkode.service spark-stun.service spark-renew.service spark-renew.timer; do
  install -m 644 "$unit" "/etc/systemd/system/$unit"
done
for name in relay stun; do
  if [[ -f "$home/$name" ]]; then cp -p "$home/$name" "$home/$name.previous"; fi
  install -m 755 "$name" "$home/$name.new"
  mv "$home/$name.new" "$home/$name"
done
systemctl daemon-reload
systemctl enable spark-sharkode spark-stun spark-renew.timer
systemctl restart spark-sharkode spark-stun spark-renew.timer
curl --retry 5 --retry-connrefused --max-time 5 -fsS http://127.0.0.1:48700/health
render http.conf https.conf
curl --retry 5 --retry-all-errors --max-time 8 --connect-to "$ip:443:127.0.0.1:443" -fsS "https://$ip/health"
systemctl is-active spark-sharkode spark-stun spark-renew.timer
