package mutant

import (
	"slices"
	"testing"
)

func TestFindCallMutants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		src   string
		kinds []Kind
		want  []string
	}{
		{
			name:  "min and max of two arguments swap, the builtins and those of math, but not of constants or a min of one's own",
			src:   "package p\n\nimport \"math\"\n\nconst c = min(1, 2)\n\nfunc f(a, b int, x, y float64) (int, float64) {\n\treturn max(a, b) + min(a, b, 3) + min(1, 2), math.Min(x, y)\n}\n\nfunc g() int {\n\tmin := func(a, b int) int { return a }\n\treturn min(1, 2)\n}\n",
			kinds: []Kind{SwapMinMax},
			want:  []string{"SWAP_MIN_MAX 8:9 max(...) -> min(...)", "SWAP_MIN_MAX 8:47 math.Min -> math.Max"},
		},
		{
			name:  "a function of strings, bytes or math calls another of the same signature, under the name the file imports it with",
			src:   "package p\n\nimport (\n\t\"bytes\"\n\t\"math\"\n\tstr \"strings\"\n)\n\nfunc f(s string, b []byte, x float64) (bool, int, float64) {\n\treturn str.HasPrefix(s, \"a\"), bytes.LastIndex(b, b), math.Floor(x)\n}\n",
			kinds: []Kind{SwapCalls},
			want: []string{
				"SWAP_CALLS 10:9 str.HasPrefix -> str.Contains",
				"SWAP_CALLS 10:32 bytes.LastIndex -> bytes.Index",
				"SWAP_CALLS 10:55 math.Floor -> math.Ceil",
			},
		},
		{
			name:  "a channel made without a capacity gets one, before a trailing comma, but not one with a capacity or another kind of make",
			src:   "package p\n\nfunc f() (chan int, chan int, chan int, []int) {\n\treturn make(chan int), make(chan int, 2), make(chan int,\n\t), make([]int, 1)\n}\n",
			kinds: []Kind{BufferChannels},
			want:  []string{"BUFFER_CHANNELS 4:9 make(chan int) -> make(chan int, 1)", "BUFFER_CHANNELS 4:44 make(chan int) -> make(chan int, 1)"},
		},
		{
			name:  "min and max stay when the other name is not the builtin, when the call parenthesizes the name or when it would spell a type no other package exports",
			src:   "package p\n\nimport \"os\"\n\nfunc f(x int, max func(int, int) int) int {\n\treturn min(x, 5)\n}\n\nfunc g(x, y int) int {\n\treturn (min)(x, y)\n}\n\nfunc h(a, b uint8) uint8 {\n\treturn min(a, b)\n}\n\nfunc i(m os.FileMode) os.FileMode {\n\treturn min(m, os.ModeDir)\n}\n",
			kinds: []Kind{SwapMinMax},
			want:  []string{"SWAP_MIN_MAX 14:9 min(...) -> max(...)", "SWAP_MIN_MAX 18:9 min(...) -> max(...)"},
		},
		{
			name:  "a call whose selector spans two lines keeps its function",
			src:   "package p\n\nimport \"strings\"\n\nfunc f(s string) bool {\n\treturn strings.\n\t\tHasPrefix(s, \"a\")\n}\n",
			kinds: []Kind{SwapCalls},
			want:  nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := optionalMutants(t, c.src, c.kinds...); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestApplyCallMutants: a separate build calls the other function, keeps
// the arguments where they were and gives a channel a capacity.
func TestApplyCallMutants(t *testing.T) {
	t.Parallel()
	src := "package p\n\nimport \"strings\"\n\nfunc f(s string, a, b int) (bool, int, chan int) {\n\treturn strings.HasSuffix(s, \"x\"), min(a, b), make(chan int)\n}\n"
	want := []string{
		"package p\n\nimport \"strings\"\n\nfunc f(s string, a, b int) (bool, int, chan int) {\n\treturn strings.Contains(s, \"x\"), min(a, b), make(chan int)\n}\n",
		"package p\n\nimport \"strings\"\n\nfunc f(s string, a, b int) (bool, int, chan int) {\n\treturn strings.HasSuffix(s, \"x\"), max(a, b), make(chan int)\n}\n",
		"package p\n\nimport \"strings\"\n\nfunc f(s string, a, b int) (bool, int, chan int) {\n\treturn strings.HasSuffix(s, \"x\"), min(a, b), make(chan int, 1)\n}\n",
	}
	kinds := []Kind{SwapCalls, SwapMinMax, BufferChannels}
	checkApplied(t, src, want, kinds...)
}
