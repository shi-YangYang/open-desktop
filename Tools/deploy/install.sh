#!/usr/bin/env bash
# Run as root in a private staging directory on an Ubuntu host dedicated to this relay.
# The release directory contains relay, SHA256SUMS and the files from Tools/deploy.
set -euo pipefail
umask 077
cd "$(dirname "$0")"
ip=$(python3 -c 'import ipaddress,sys; print(ipaddress.IPv4Address(sys.argv[1]))' "${1:?supply the public IPv4 address}")
test "$(id -u)" -eq 0
exec 9>/run/spark-sharkode-install.lock
flock -n 9 || { echo "Another relay deployment is running" >&2; exit 1; }
home=/opt/spark-sharkode
acme="$home/certbot/bin/certbot"
conf=/etc/nginx/sites-available/spark-sharkode
link=/etc/nginx/sites-enabled/spark-sharkode
units=(spark-sharkode.service spark-renew.service spark-renew.timer)
services=(spark-sharkode spark-renew.timer)
mode=${2:---install}
legacy=/etc/systemd/system/spark-stun.service
legacy_enabled=0
legacy_active=0
sha256sum -c SHA256SUMS
test -s /etc/spark-sharkode/relay.env
grep -Fxq "SPARK_SHARKODE_PUBLIC_URL=https://$ip" /etc/spark-sharkode/relay.env
if [[ "$mode" == --update ]]; then
  # CD updates an existing installation only. Never bootstrap a new host,
  # rewrite its environment, request a certificate or replace its data.
  [[ "$link" -ef "$conf" && -s /etc/letsencrypt/live/spark-sharkode/fullchain.pem ]]
  grep -Eq '^SPARK_SHARKODE_ADMIN_KEY=.+' /etc/spark-sharkode/relay.env
  id spark-sharkode >/dev/null
else
  [[ "$mode" == --install && -x "$acme" ]]
  install -d -m 0755 /var/lib/spark-acme/.well-known/acme-challenge "$home"
fi
render() {
  local file="$conf.new"
  sed "s/@IP@/$ip/g" "$@" > "$file"
  if [[ "$mode" == --install && -e "$conf" ]]; then cp -p "$conf" "$conf.previous"; fi
  mv "$file" "$conf"
  [[ -L "$link" ]] || ln -s "$conf" "$link"
  if ! nginx -t; then
    if [[ "$mode" == --update ]]; then return 1; fi
    if [[ -f "$conf.previous" ]]; then mv "$conf.previous" "$conf"; else rm -f "$link" "$conf"; fi
    return 1
  fi
  systemctl reload nginx
}
if [[ "$mode" == --install && ! -s /etc/letsencrypt/live/spark-sharkode/fullchain.pem ]]; then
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
  rm -f "$challenge"
  trap - EXIT
fi
openssl x509 -in /etc/letsencrypt/live/spark-sharkode/fullchain.pem -noout -checkip "$ip" -dates
if ! id spark-sharkode >/dev/null 2>&1; then
  useradd --system --user-group --home-dir /var/lib/spark-sharkode --no-create-home --shell /usr/sbin/nologin spark-sharkode
fi
health() {
  curl --retry 5 --retry-connrefused --max-time 5 -fsS --noproxy '*' http://127.0.0.1:48700/health
}
rollback() {
  echo "Deployment failed; restoring the previous relay and web configuration" >&2
  local failed=0 file
  for file in "${files[@]}"; do mv -f "$file.previous" "$file" || failed=1; done
  systemctl daemon-reload || failed=1
  if ((legacy_enabled)); then systemctl enable spark-stun.service || failed=1; fi
  if ((legacy_active)); then systemctl start spark-stun.service || failed=1; fi
  systemctl restart "${services[@]}" || failed=1
  nginx -t && systemctl reload nginx || failed=1
  health || failed=1
  if ((failed)); then echo "Rollback incomplete; inspect the server" >&2; fi
  exit 1
}
if [[ "$mode" == --update ]]; then
  files=("$home/relay" "$conf" "${units[@]/#//etc/systemd/system/}")
  # Keep the previous responder available for rollback until all health checks pass.
  if [[ -f "$legacy" ]]; then
    grep -Fxq "ExecStart=$home/stun" "$legacy"
    files+=("$legacy")
    if [[ -f "$home/stun" ]]; then files+=("$home/stun"); fi
    if systemctl is-enabled --quiet spark-stun.service; then legacy_enabled=1; fi
    if systemctl is-active --quiet spark-stun.service; then legacy_active=1; fi
  fi
  for file in "${files[@]}"; do cp -p "$file" "$file.previous"; done
  trap rollback EXIT
  trap 'exit 1' HUP INT TERM
fi
for unit in "${units[@]}"; do
  install -m 644 "$unit" "/etc/systemd/system/$unit.new"
  mv "/etc/systemd/system/$unit.new" "/etc/systemd/system/$unit"
done
if [[ "$mode" == --install && -f "$home/relay" ]]; then cp -p "$home/relay" "$home/relay.previous"; fi
install -m 755 relay "$home/relay.new"
mv "$home/relay.new" "$home/relay"
systemctl daemon-reload
if [[ "$mode" == --install ]]; then systemctl enable "${services[@]}"; fi
systemctl restart "${services[@]}"
health
render http.conf https.conf
check() {
  local result
  result=$(curl --noproxy '*' --max-time 8 --connect-to "$ip:443:127.0.0.1:443" \
    -sS -o /dev/null -w '%{http_code}:%{redirect_url}' "https://$ip$1") || return 1
  printf '%s -> %s\n' "$1" "$result"
  [[ "$result" == "$2" ]]
}
# Nginx reload is asynchronous: allow the new workers to take over.
for attempt in 1 2 3 4 5; do
  if check / "302:https://$ip/download"; then break; fi
  if [[ "$attempt" == 5 ]]; then exit 1; fi
  sleep 1
done
check /health 204:
check /download 200:
if [[ "$mode" == --update ]]; then
  check /myadmin 200:
  check /myadmin/app.js 200:
  check /myadmin/style.css 200:
fi
for service in "${services[@]}"; do systemctl is-active "$service"; done
if [[ -f "$legacy" ]]; then
  grep -Fxq "ExecStart=$home/stun" "$legacy"
  systemctl disable --now spark-stun.service
  rm -f "$legacy" "$home/stun"
  systemctl daemon-reload
  if systemctl is-active --quiet spark-stun.service; then exit 1; fi
fi
trap - EXIT HUP INT TERM
