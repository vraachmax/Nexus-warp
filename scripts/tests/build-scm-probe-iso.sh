#!/usr/bin/env bash
# Build the isolated TCP peer used by native-installer-smoke.ps1.
set -euo pipefail

output=$1
peer=$2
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
cp /bin/busybox "$work/overlay/busybox"
install -m 755 "$peer" "$work/overlay/nexus-probe-peer"
cat > "$work/overlay/nexus-init" <<'INIT'
#!/busybox sh
set -eux
bb=/busybox
export PATH=/bin:/sbin
$bb mkdir -p /proc /sys /dev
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
# The ULA is confined to this guest NIC. Keep the IPv4 marker available
# even if the kernel cannot configure IPv6; the IPv6 controls then fail.
if ! (echo 0 > /proc/sys/net/ipv6/conf/eth0/accept_dad &&
    $bb ip -6 addr add fd23:4e58:53::2/64 dev eth0); then
    echo 'SCM probe peer IPv6 address configuration failed' >&2
fi
# Resolve the host vNIC by ARP or neighbor discovery on this internal switch.
exec /nexus-probe-peer
INIT
chmod +x "$work/overlay/nexus-init"
(cd "$work/overlay" && printf '%s\n' nexus-init busybox nexus-probe-peer | cpio --quiet -o -H newc | gzip) >> "$work/iso/boot/initrd"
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
