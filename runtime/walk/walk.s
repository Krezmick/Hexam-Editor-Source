	.text
	.globl table, _start
_start:
table:	.fill 30, 4, 0
	.byte 0xe9
	.long before_ - . - 4
	.byte 0xe9
	.long after_ - . - 4
	.byte 0xe9
	.long toggle_ - . - 4
	.byte 0xe9
	.long hold_ - . - 4
	.byte 0xe9
	.long look_ - . - 4
	.byte 0xe9
	.long act_ - . - 4
	.byte 0xe9
	.long enter_ - . - 4
	.byte 0xe9
	.long wheel_ - . - 4
	.byte 0xe9
	.long kept_ - . - 4
	/* in place of a call that takes edi = the camera */
before_: pushal
	pushl %edi
	call before
	addl $4, %esp
	popal
	jmp *table+52
	/* esi = the camera, 8(%ebp) = what has the time; stands for one instruction */
after_:	pushal
	movl 8(%ebp), %eax
	pushl 12(%eax)
	pushl %esi
	call after
	addl $8, %esp
	popal
	movl 0xd0(%ebx), %edi
	ret
	/* stdcall with the switch; when the key is dealt with, the two instructions after the call are left out */
toggle_: pushal
	pushl 36(%esp)
	call toggle
	addl $4, %esp
	testl %eax, %eax
	popal
	jnz 1f
	jmp *table+56
1:	addl $7, (%esp)
	ret $4
	/* the same for the key that is held in the original */
hold_:	pushal
	pushl %ebp
	pushl 40(%esp)
	call hold
	addl $8, %esp
	testl %eax, %eax
	popal
	jnz 1f
	jmp *table+64
1:	addl $4, %esp
	addl $4, %esp
	jmp *table+68
	/* in place of a test and a jump; eax = the part of a hero that decides */
look_:	pushal
	pushl %eax
	call looking
	addl $4, %esp
	testl %eax, %eax
	popal
	jnz 1f
	addl $4, %esp
	jmp *table+72
1:	ret
	/* the same; esi = that part, ebp = the controls */
act_:	pushal
	pushl %ebp
	pushl %esi
	call act
	addl $8, %esp
	cmpl $1, %eax
	popal
	jb 1f
	ja 2f
	addl $4, %esp
	jmp *table+76
1:	ret
2:	addl $4, %esp
	jmp *table+80
	/* a jump in place of the first two instructions of a question about edi, stdcall with one argument */
enter_:	pushal
	call denied
	testl %eax, %eax
	popal
	jnz 1f
	subl $12, %esp
	cmpb $0, 16(%esp)
	jmp *table+104
1:	xorb %al, %al
	ret $4
	/* in place of two instructions that read the wheel, at 0x1c of the caller; the ways of the mouse are before it */
wheel_:	pushal
	pushl 64(%esp)
	pushl 64(%esp)
	pushl 64(%esp)
	call wheel
	addl $12, %esp
	testl %eax, %eax
	popal
	jz 1f
	movl $0, 32(%esp)
1:	fildl 32(%esp)
	movl 32(%esp), %eax
	ret
	/* in place of an instruction that reads the angle of a view, ecx, to keep a copy of it */
kept_:	pushal
	pushl %ecx
	call kept
	addl $4, %esp
	popal
	ret
