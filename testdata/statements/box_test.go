package statements

import "testing"

func TestBox(t *testing.T) {
	var b Box
	b.Add("a")
	b.Add("b")
	if i, err := b.Find("b"); i != 1 || err != nil {
		t.Fatalf("Find(b) = %d, %v", i, err)
	}
	if _, err := b.Find("c"); err == nil {
		t.Fatal("Find(c) found it")
	}
}

func TestMap(t *testing.T) {
	Map([]int{1}, func(x int) int { return x + 1 })
}
