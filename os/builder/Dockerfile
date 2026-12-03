# Hearth image builder: everything needed to produce bootable disk images.
FROM debian:trixie
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      mmdebstrap debian-archive-keyring ca-certificates curl gnupg sqv arch-test \
      fdisk dosfstools e2fsprogs rsync xz-utils util-linux mount \
      qemu-system-x86 qemu-system-modules-opengl libegl1 libopengl0 libgl1 libgl1-mesa-dri ovmf socat \
    && rm -rf /var/lib/apt/lists/*
# Raspberry Pi archive key (for the Pi image's kernel, firmware, Chromium and Widevine),
# taken from Raspberry Pi's current keyring package over HTTPS (the old standalone key file
# uses SHA-1 bindings that Debian's verifier rejects), then checked against their signed
# trixie Release file before it's trusted.
RUN set -eux; cd /tmp; \
    f=$(curl -fsSL https://archive.raspberrypi.com/debian/dists/trixie/main/binary-arm64/Packages.gz \
        | gunzip | awk '/^Package: raspberrypi-archive-keyring$/,/^$/' | sed -n 's/^Filename: //p' | tail -1); \
    curl -fsSL -o k.deb "https://archive.raspberrypi.com/debian/$f"; \
    dpkg-deb -x k.deb k; \
    install -m 0644 k/usr/share/keyrings/raspberrypi-archive-keyring.pgp /usr/share/keyrings/raspberrypi-archive-keyring.gpg; \
    curl -fsSL -o InRelease https://archive.raspberrypi.com/debian/dists/trixie/InRelease; \
    sqv --keyring /usr/share/keyrings/raspberrypi-archive-keyring.gpg --message --output InRelease.txt InRelease; \
    rm -rf k k.deb InRelease InRelease.txt
COPY build-image.sh boot-test.sh /usr/local/bin/
