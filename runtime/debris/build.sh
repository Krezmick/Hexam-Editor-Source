set -e
cd "$(dirname "$0")"
gcc -m32 -march=i686 -mfpmath=387 -mno-sse -O2 -ffast-math -fno-pic -fno-pie -ffreestanding -fno-stack-protector -fno-asynchronous-unwind-tables -fno-exceptions -mpreferred-stack-boundary=2 -fomit-frame-pointer -fno-strict-aliasing -fno-tree-loop-distribute-patterns -Wall -c debris.c -o /tmp/dc.o
gcc -m32 -c debris.s -o /tmp/ds.o
printf 'SECTIONS { . = 0; .all : { /tmp/ds.o(.text) *(.text*) *(.rodata*) *(.data*) } .room : { *(.bss*) *(COMMON) } /DISCARD/ : { *(.comment) *(.note*) *(.eh_frame*) } }' > /tmp/d.ld
ld -m elf_i386 -T /tmp/d.ld -q -e 0 /tmp/ds.o /tmp/dc.o -o /tmp/d.elf
objcopy -O binary -j .all /tmp/d.elf debris.bin
readelf -rW /tmp/d.elf | awk '$3=="R_386_32"{print $1}' > debris.rel
python3 -c "
import subprocess
for l in subprocess.run(['readelf','-SW','/tmp/d.elf'],capture_output=True,text=True).stdout.splitlines():
    if ' .room ' in l: f=l.split('.room')[1].split(); print(int(f[1],16)+int(f[3],16))" > debris.size
