install -m 755 deploy/servermanagement-update.sh /usr/local/sbin/servermanagement-update
install -m 644 deploy/servermanagement-update.service deploy/servermanagement-update.timer /etc/systemd/system/
systemctl daemon-reload
systemctl start servermanagement-update
systemctl enable --now servermanagement-update.timer