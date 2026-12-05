#!/bin/sh
set -eu
if [ "$(uname -s)" != Linux ]; then echo "This installer is for Linux with systemd." >&2; exit 1; fi
if [ "$(id -u)" -ne 0 ]; then echo "Run as root, or use the manual non-root deployment in DEPLOYMENT.md." >&2; exit 1; fi
command -v systemctl >/dev/null 2>&1 || { echo "systemd is required; use manual deployment on other systems." >&2; exit 1; }
richme_release_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
getent passwd richme >/dev/null 2>&1 || useradd --system --home-dir /var/lib/richme --shell /usr/sbin/nologin richme
install -d -m 0755 /opt/richme /etc/richme
install -d -o richme -g richme -m 0700 /var/lib/richme
install -m 0755 "$richme_release_root/bin/ledger" /opt/richme/ledger.next
mv /opt/richme/ledger.next /opt/richme/ledger
cp -R "$richme_release_root/web" /opt/richme/
install -d -m 0755 /opt/richme/deploy
install -m 0755 "$richme_release_root/deploy/backup-offsite.sh" /opt/richme/deploy/
if [ ! -e /etc/richme/config.json ]; then
 /opt/richme/ledger init --config /etc/richme/config.json --data-dir /var/lib/richme --web-dir /opt/richme/web --listen 127.0.0.1:18770 --backup-dir /var/lib/richme/backups
 chown root:richme /etc/richme/config.json
 chmod 0640 /etc/richme/config.json
fi
install -m 0644 "$richme_release_root/deploy/richme.service" /etc/systemd/system/richme.service
for richme_unit in richme-monitor.service richme-monitor.timer richme-offsite.service richme-offsite.timer; do
 install -m 0644 "$richme_release_root/deploy/$richme_unit" "/etc/systemd/system/$richme_unit"
done
systemctl daemon-reload
systemctl enable richme.service
systemctl restart richme.service
systemctl enable --now richme-monitor.timer
if [ -f /etc/richme/offsite.env ]; then systemctl enable --now richme-offsite.timer; fi
echo "RICHME installed. Open http://127.0.0.1:18770 to create the administrator."
