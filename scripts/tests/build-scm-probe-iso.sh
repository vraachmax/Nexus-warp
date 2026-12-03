#!/usr/bin/env bash
# Build the isolated TCP peer used by native-installer-smoke.ps1.
set -euo pipefail

output=$1
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
kernel=$(find /boot -maxdepth 1 -name 'vmlinuz-*-generic' -printf '%f\n' | sort -V | tail -1)
version=${kernel#vmlinuz-}
test -n "$version"
mkdir -p "$work/iso/boot/grub" "$work/overlay"
cp -R /etc/initramfs-tools "$work/config"
printf 'MODULES=list\n' > "$work/config/conf.d/nexus-probe"
printf '\nhv_vmbus\nhv_netvsc\n' >> "$work/config/modules"
mkinitramfs -d "$work/config" -o "$work/iso/boot/initrd" "$version"
cp "/boot/$kernel" "$work/iso/boot/linux"
cp /bin/busybox "$work/overlay/nexus-busybox"
CGO_ENABLED=0 go build -o "$work/overlay/nexus-probe-peer" scripts/tests/scm-probe-peer.go
cat > "$work/overlay/nexus-init" <<'INIT'
#!/nexus-busybox sh
set -eux
bb=/nexus-busybox
export PATH=/bin:/sbin
$bb mount -t proc proc /proc
$bb mount -t sysfs sysfs /sys
$bb mount -t devtmpfs devtmpfs /dev
[ -d /sys/module/hv_vmbus ] || $bb modprobe hv_vmbus
[ -d /sys/module/hv_netvsc ] || $bb modprobe hv_netvsc
for i in $($bb seq 1 30); do
    [ -d /sys/class/net/eth0 ] && break
    $bb sleep 1
done
# No default gateway or DNS. The second address is a closed VPN fixture endpoint.
$bb ip addr add 198.19.64.2/24 dev eth0
$bb ip addr add 198.19.64.3/24 dev eth0
$bb ip link set eth0 up
exec /nexus-probe-peer
INIT
chmod +x "$work/overlay/nexus-init"
(cd "$work/overlay" && printf '%s\n' nexus-init nexus-busybox nexus-probe-peer | cpio --quiet -o -H newc | gzip) >> "$work/iso/boot/initrd"
cat > "$work/iso/boot/grub/grub.cfg" <<'GRUB'
serial --unit=0 --speed=115200
terminal_output serial console
set timeout=0
menuentry 'NEXUS isolated SCM probe' {
    linux /boot/linux rdinit=/nexus-init net.ifnames=0 console=tty0 console=ttyS0,115200
    initrd /boot/initrd
}
GRUB
grub-mkrescue -d /usr/lib/grub/i386-pc -o "$output" "$work/iso"
chmod a+r "$output"
