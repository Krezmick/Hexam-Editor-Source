	.text
	.globl table, _start
_start:
table:	.fill 3, 4, 0
	.long notes
	.fill 12, 4, 0
	.byte 0xe9
	.long seen_ - . - 4
	.byte 0xe9
	.long pieces - . - 4
	.byte 0xe9
	.long stays_ - . - 4
	/* in place of a call; ebx = the part of a thing that plays its clips.
	   When there is nothing more to do, the caller goes on at its end. */
seen_:	pushal
	pushl %ebx
	call seen
	addl $4, %esp
	testl %eax, %eax
	popal
	jz 1f
	pushl table+20
	popl (%esp)
1:	jmp *table+8
	/* in place of the call that removes a thing, with three arguments */
stays_:	pushal
	pushl 40(%esp)
	call stays
	addl $4, %esp
	testl %eax, %eax
	popal
	jnz 1f
	jmp *table+24
1:	ret $12
