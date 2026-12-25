set -e
cd "$(dirname "$0")"
gcc -m32 -march=i686 -mfpmath=387 -mno-sse -O2 -ffast-math -fno-pic -fno-pie -ffreestanding -fno-stack-protector -fno-asynchronous-unwind-tables -fno-exceptions -mpreferred-stack-boundary=2 -fomit-frame-pointer -fno-strict-aliasing -Wall -c walk.c -o /tmp/wc.o
gcc -m32 -c walk.s -o /tmp/ws.o
printf 'SECTIONS { . = 0; .all : { /tmp/ws.o(.text) *(.text*) *(.rodata*) } /DISCARD/ : { *(.comment) *(.note*) *(.eh_frame*) } }' > /tmp/w.ld
ld -m elf_i386 -T /tmp/w.ld -q -e 0 /tmp/ws.o /tmp/wc.o -o /tmp/w.elf
objcopy -O binary -j .all /tmp/w.elf walk.bin
readelf -rW /tmp/w.elf | awk '$3=="R_386_32"{print $1}' > walk.rel
