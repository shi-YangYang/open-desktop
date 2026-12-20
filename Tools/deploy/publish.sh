#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
umask 077
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
printf '%s\n' "${RELAY_SSH_KEY:?Missing deployment key}" > "$work/key"
printf '%s\n' "${RELAY_KNOWN_HOSTS:?Missing verified host key}" > "$work/known_hosts"
unset RELAY_SSH_KEY RELAY_KNOWN_HOSTS

origin=${SPARK_SHARKODE_PUBLIC_URL:?Missing relay URL}
ip=$(python3 -c 'import ipaddress,sys; print(ipaddress.IPv4Address(sys.argv[1]))' "${origin#https://}")
port=${RELAY_SSH_PORT:-22}
[[ "$origin" == "https://$ip" && "${RELAY_SSH_USER:?Missing SSH user}" =~ ^[a-zA-Z_][a-zA-Z0-9_-]*$ ]] ||
  { echo "Expected https://IPv4 and an SSH account name" >&2; exit 1; }
[[ "$port" =~ ^[1-9][0-9]{0,4}$ && "$port" -le 65535 ]] || { echo "Invalid SSH port" >&2; exit 1; }

# Keep deployment credentials on the runner. Stream only the allowlisted archive.
remote=$(cat <<'REMOTE'
set -eu
umask 077
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
cd "$stage"
tar -xzf -
if [ "$(id -u)" -eq 0 ]; then
  bash install.sh "$ip" --update
else
  sudo -n bash install.sh "$ip" --update
fi
REMOTE
)
ssh -T -F /dev/null -p "$port" -i "$work/key" \
  -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes \
  -o UserKnownHostsFile="$work/known_hosts" -o GlobalKnownHostsFile=/dev/null \
  -o ConnectTimeout=15 -o ServerAliveInterval=15 -o ForwardAgent=no \
  "$RELAY_SSH_USER@$ip" "ip=$ip; $remote" < build/open-desktop-relay.tar.gz
