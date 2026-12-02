#!/bin/sh
# apt-repo.sh <tag> <dir>
# Builds a signed apt repository in <dir> from the Debian packages of release <tag>: the packages under
# pool/, dists/stable with InRelease and Release.gpg, and the public key as agent-cockpit.gpg. Signs with
# the armored private key in $APT_SIGNING_KEY. With APT_PACKAGES set to a folder, takes the packages from
# there instead of the release (CI tests the repository that way). Needs gh, gpg and apt-ftparchive.
set -eu
tag="$1" dir="$2"
: "${APT_SIGNING_KEY:?the armored private key to sign with}"

export GNUPGHOME="$(mktemp -d)"
trap 'rm -rf "$GNUPGHOME"' EXIT
printf '%s\n' "$APT_SIGNING_KEY" | gpg --batch --quiet --import
key="$(gpg --batch --list-secret-keys --with-colons | awk -F: '$1 == "fpr" { print $10; exit }')"

mkdir -p "$dir/pool/main"
if [ -n "${APT_PACKAGES:-}" ]; then
  cp "$APT_PACKAGES"/*.deb "$dir/pool/main/"
else
  gh release download "$tag" --repo "${GITHUB_REPOSITORY:-pedro-rodiguero/agent-cockpit}" --pattern '*.deb' --dir "$dir/pool/main" --clobber
fi
ls "$dir/pool/main"/*.deb >/dev/null

cd "$dir"
for arch in amd64 arm64; do
  mkdir -p "dists/stable/main/binary-$arch"
  apt-ftparchive --arch "$arch" packages pool > "dists/stable/main/binary-$arch/Packages"
  gzip -9kf "dists/stable/main/binary-$arch/Packages"
done
apt-ftparchive \
  -o APT::FTPArchive::Release::Origin=agent-cockpit \
  -o APT::FTPArchive::Release::Label=agent-cockpit \
  -o APT::FTPArchive::Release::Suite=stable \
  -o APT::FTPArchive::Release::Codename=stable \
  -o APT::FTPArchive::Release::Architectures="amd64 arm64" \
  -o APT::FTPArchive::Release::Components=main \
  release dists/stable > Release.tmp
mv Release.tmp dists/stable/Release
gpg --batch --yes --local-user "$key" --clearsign -o dists/stable/InRelease dists/stable/Release
gpg --batch --yes --local-user "$key" --armor --detach-sign -o dists/stable/Release.gpg dists/stable/Release
gpg --batch --export "$key" > agent-cockpit.gpg

cat > index.html <<HTML
<!doctype html><meta charset="utf-8"><title>agent-cockpit apt repository</title>
<p>Debian and Ubuntu packages of <a href="https://github.com/pedro-rodiguero/agent-cockpit">agent-cockpit</a> $tag.
See the README for how to add this repository.
HTML
