#!/bin/bash
# Installs the latest GitHub release if it is not already the active one.
set -euo pipefail

repo_url="https://github.com/patklaey/ServerManagement"
install_dir="/opt/servermanagement"
asset="servermanagement-linux-arm64.tar.gz"

# releases/latest redirects to .../releases/tag/<tag>
latest_url=$(curl -fsSL -o /dev/null -w '%{url_effective}' "${repo_url}/releases/latest")
tag=${latest_url##*/}
if [[ ! ${tag} =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "No usable release found (got '${tag}')" >&2
    exit 1
fi

target="${install_dir}/releases/${tag}"
if [[ $(readlink "${install_dir}/current" || true) == "${target}" ]]; then
    echo "Already on ${tag}"
    exit 0
fi

mkdir -p "${install_dir}/releases"
tmp=$(mktemp -d "${install_dir}/tmp.XXXXXX")
trap 'rm -rf "${tmp}"' EXIT

curl -fsSL -o "${tmp}/${asset}" "${repo_url}/releases/download/${tag}/${asset}"
curl -fsSL -o "${tmp}/SHA256SUMS" "${repo_url}/releases/download/${tag}/SHA256SUMS"
(cd "${tmp}" && sha256sum --check --quiet SHA256SUMS)

mkdir "${tmp}/bin"
tar -C "${tmp}/bin" -xzf "${tmp}/${asset}"
chmod 755 "${tmp}/bin"

rm -rf "${target}"
mv "${tmp}/bin" "${target}"
# Renaming a new symlink over the old one switches versions atomically.
ln -s "${target}" "${tmp}/current"
mv -T "${tmp}/current" "${install_dir}/current"

echo "Installed ${tag}"
