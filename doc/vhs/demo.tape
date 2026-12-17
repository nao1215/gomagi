# VHS tape for the README demo: gomagi on nao1215/jose at a fixed commit.
# Regenerate from the repository root with `make demo`, which builds gomagi
# and runs `vhs doc/vhs/demo.tape`. The clone needs the network once.

Output doc/images/demo.gif

Set Shell "bash"
Set FontSize 16
Set Width 1200
Set Height 720
Set Padding 20
Set Theme "Dracula"
Set TypingSpeed 40ms

Hide
Type "export PATH=$PWD:$PATH PS1='$ ' COLUMNS=100 GOEXPERIMENT=jsonv2"
Enter
Type "rm -rf /tmp/gomagi-demo && git clone -q https://github.com/nao1215/jose /tmp/gomagi-demo && git -C /tmp/gomagi-demo checkout -q 3cc5388acfa992235102c282af1498c00fd9a22d && cd /tmp/gomagi-demo && go test ./... >/dev/null && clear && echo ready"
Enter
Wait+Screen@180s /ready/
Type "clear"
Enter
Show

Type "gomagi run ./..."
Sleep 500ms
Enter
# The output is longer than the screen, and Screen reads the rows from the
# top, so this waits for the prompt to come back on the cursor's line.
Wait+Line@180s /^\$ *$/
Sleep 4s
