package raw

import "testing"

func TestWritten(t *testing.T) {
	if n, err := Written(`\\.\C:`); err != nil || n <= 0 {
		t.Error(n, err)
	}
}
