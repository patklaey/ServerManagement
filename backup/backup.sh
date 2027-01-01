#!/bin/bash

usage() {
    echo "Usage: $0 -c <config file>" >&2
    exit 1
}

config=""
while getopts "c:" option; do
    case ${option} in
        c) config=${OPTARG} ;;
        *) usage ;;
    esac
done
[[ -n ${config} ]] || usage

if [[ ! -f ${config} || ! -r ${config} ]]; then
    echo "Config file not readable: ${config}" >&2
    exit 1
fi

# Without a slash, source would search PATH first
[[ ${config} == */* ]] || config="./${config}"
source "${config}"

echo "################################################################################"
echo "Starting backup"
date

# Mount the backup disk
mount --rw UUID=${BACKUP_DISK_UUID} /mnt/backup/

mountExitCode=$?

if [[ ${mountExitCode} -ne 0 ]]; then
    echo "Mounting /dev/sdb1 failed: ${mountExitCode} stopping here"
    echo -e "\nBackup finished with errors"
    echo "################################################################################"
    exit 1;
fi

# Create DB backup directory if it does not exist
mkdir -p /root/db_backup

# Save owncloud database
echo -e "\nSaving owncloud database..."
docker exec owncloud-db sh -c "mariadb-dump -u ${OWNCLOUD_DB_USER} -p'${OWNCLOUD_DB_PASSWORD}' --opt --quote-names --skip-set-charset --default-character-set=latin1 ${OWNCLOUD_DATABASE} > /backup/owncloud-utf.sql"
cp -p /root/db_backup/owncloud-utf.sql /mnt/backup/owncloud-utf.sql

# Save the owncloud directory
docker compose --env-file /data/operations/docker/docker-owncloud/.env -f /data/operations/docker/docker-owncloud/docker-compose.yaml stop
echo -e "\nSaving owncloud directory..."
rsync --verbose --archive -h /data/owncloud /mnt/backup/home/

# Save owncloud docker volumes
rsync --verbose --archive -h /data/docker-volumes/owncloud-database /mnt/backup/docker-volumes
rsync --verbose --archive -h /data/docker-volumes/owncloud-backup /mnt/backup/docker-volumes
docker compose --env-file /data/operations/docker/docker-owncloud/.env -f /data/operations/docker/docker-owncloud/docker-compose.yaml start

# Save all pictures
echo -e "\nSaving pictures..."
rsync --verbose --archive -h /data/pat/Pictures /mnt/backup/home/pat/

# Save blog database
echo -e "\nSaving blog database..."
docker exec wordpress-db sh -c "mariadb-dump -u ${WORDPRESS_DB_USER} -p'${WORDPRESS_DB_PASSWORD}' --opt --quote-names --skip-set-charset --default-character-set=latin1 ${WORDPRESS_DATABASE} > /backup/wordpress-utf.sql"
cp -p /root/db_backup/wordpress-utf.sql /mnt/backup/wordpress-utf.sql

# Save blog volumes
docker compose --env-file /data/operations/docker/docker-wordpress/.env -f /data/operations/docker/docker-wordpress/docker-compose.yaml stop
rsync --verbose --archive -h /data/docker-volumes/wordpress-database /mnt/backup/docker-volumes

# Save blog media
echo -e "\nSaving blog media..."
rsync --verbose --archive -h /data/blog-uploads /mnt/backup/home/
docker compose --env-file /data/operations/docker/docker-wordpress/.env -f /data/operations/docker/docker-wordpress/docker-compose.yaml start

# Save config data
echo -e "\nSaving /etc..."
rsync --verbose --archive -h /etc /mnt/backup/config/

# Save root data
echo -e "\nSaving /root..."
rsync --verbose --archive -h /root /mnt/backup/root/

# Save operations data
echo -e "\nSaving /data/operations..."
rsync --verbose --archive -h /data/operations /mnt/backup/operations/

sync

# As information show filesystem usage stats
echo -e "\n"
df -h

# Unmount the backup disk
umount /mnt/backup

echo -e "\nBackup finished"
date
echo "################################################################################"

