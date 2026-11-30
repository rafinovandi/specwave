package correlate

// sharesRun reports whether a and b have a common substring of at least n
// Unicode code points (the relay check, FR-41). It is a Rabin-Karp search:
// every n-code-point window of the shorter text is hashed into an index,
// then the windows of the longer text are rolled over it, and each hash hit
// is confirmed by comparing the code points, so a hash collision never
// counts as a match. Time and memory are linear in the lengths.
func sharesRun(a, b string, n int) bool {
	if n <= 0 {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) < n || len(rb) < n {
		return false
	}
	if len(ra) > len(rb) {
		ra, rb = rb, ra
	}
	const base = 1_000_003
	var pow uint64 = 1
	for i := 1; i < n; i++ {
		pow *= base
	}
	index := make(map[uint64][]int, len(ra)-n+1)
	var h uint64
	for i, r := range ra {
		if i >= n {
			h -= uint64(ra[i-n]) * pow
		}
		h = h*base + uint64(r)
		if i >= n-1 {
			index[h] = append(index[h], i-n+1)
		}
	}
	h = 0
	for i, r := range rb {
		if i >= n {
			h -= uint64(rb[i-n]) * pow
		}
		h = h*base + uint64(r)
		if i < n-1 {
			continue
		}
		for _, start := range index[h] {
			if equalRunes(ra[start:start+n], rb[i-n+1:i+1]) {
				return true
			}
		}
	}
	return false
}

func equalRunes(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
