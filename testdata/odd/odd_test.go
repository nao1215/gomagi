package odd

import "testing"

func TestAllowed(t *testing.T) {
	t.Parallel()
	cases := []struct{ owner, locked, admin, want Level }{
		{true, false, false, true},
		{true, true, false, true},
		{true, true, true, true},
		{false, false, false, false},
		{false, true, true, true},
		{false, true, false, false},
		{false, false, true, true},
	}
	for _, c := range cases {
		if got := Allowed(c.owner, c.locked, c.admin); got != c.want {
			t.Errorf("Allowed(%v, %v, %v) = %v", c.owner, c.locked, c.admin, got)
		}
	}
}

func TestWithin(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]Level{0: false, 1: true, 2: true, 3: true, 4: false} {
		if got := Within(n, 1, 3); got != want {
			t.Errorf("Within(%d, 1, 3) = %v", n, got)
		}
	}
}

func TestHidden(t *testing.T) {
	t.Parallel()
	cases := []struct{ a, b, c, d, want uint8 }{
		{4, 2, 1, 0, 9},
		{3, 5, 1, 0, 16},
		{3, 3, 1, 9, 6},
		{3, 3, 9, 9, 6},
		{3, 2, 1, 9, 5},
		{2, 2, 5, 5, 4},
		{3, 3, 1, 0, 253},
	}
	for _, c := range cases {
		if got := Hidden(c.a, c.b, c.c, c.d); got != c.want {
			t.Errorf("Hidden(%d, %d, %d, %d) = %d, want %d", c.a, c.b, c.c, c.d, got, c.want)
		}
	}
}

func TestJoin(t *testing.T) {
	t.Parallel()
	if got := Join("a", "b"); got != "ab" {
		t.Errorf(`Join("a", "b") = %q`, got)
	}
	if got := Join("b", "a"); got != "ab" {
		t.Errorf(`Join("b", "a") = %q`, got)
	}
	if got := Join(2, 3); got != 5 {
		t.Errorf("Join(2, 3) = %d", got)
	}
}

func TestOffer(t *testing.T) {
	t.Parallel()
	ch := make(chan int, 1)
	if !Offer(ch, 1) {
		t.Error("Offer on an empty channel = false")
	}
	if Offer(ch, 5) {
		t.Error("Offer on a full channel = true")
	}
	if got := <-ch; got != 2 {
		t.Errorf("received %d, want 2", got)
	}
}

func TestAhead(t *testing.T) {
	t.Parallel()
	if got := Ahead(&Counter{n: 1}); got != 6 {
		t.Errorf("Ahead = %d, want 6", got)
	}
}

func TestTally(t *testing.T) {
	t.Parallel()
	if got := Tally([]int{2, 3}); got != 5 {
		t.Errorf("Tally = %d, want 5", got)
	}
}

func TestPositive(t *testing.T) {
	t.Parallel()
	if err := Positive(0); err == nil {
		t.Error("Positive(0) = nil")
	}
	if err := Positive(1); err != nil {
		t.Errorf("Positive(1) = %v", err)
	}
}
