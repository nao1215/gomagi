package secondcall

var cached int

func Value() int {
	if cached != 0 {
		return cached + 1
	}
	cached = 2
	return 3
}
