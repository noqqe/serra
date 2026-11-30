package serra

import "testing"

func TestWebAdd(t *testing.T) {
	tests := []struct{ a, b, want int64 }{{1, 2, 3}, {0, 0, 0}, {-5, 3, -2}, {1 << 40, 1, 1<<40 + 1}}
	for _, tt := range tests {
		if got := add(tt.a, tt.b); got != tt.want {
			t.Errorf("add(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
