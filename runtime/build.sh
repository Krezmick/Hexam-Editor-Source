#!/bin/sh
# Builds d3d9.dll with MinGW-w64 (32 bits, like the game).
cd "$(dirname "$0")" && i686-w64-mingw32-gcc -O2 -Wall -Wextra -Wno-cast-function-type -Wno-incompatible-pointer-types \
  -fno-builtin -fno-tree-loop-distribute-patterns -nostdlib -shared -o d3d9.dll d3d9.c d3d9.def -lkernel32 -luser32 \
  -Wl,--enable-stdcall-fixup,-e,_DllMain@12,--no-insert-timestamp -s
