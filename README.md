ServerManagement
================

This repository holds some simple scripts which makes my server management easier

To get the backup disk UUID run the following command: 
```bash
blkid
```

To install the servermangement-update daemon run
```bash
git clone https://github.com/patklaey/ServerManagement.git && cd ServerManagement
install -m 755 deploy/servermanagement-update.sh /usr/local/sbin/servermanagement-update
install -m 644 deploy/servermanagement-update.service deploy/servermanagement-update.timer /etc/systemd/system/
systemctl daemon-reload
systemctl start servermanagement-update
systemctl enable --now servermanagement-update.timer
```