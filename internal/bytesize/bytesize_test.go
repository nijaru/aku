package bytesize

import "testing"

func TestBodySizeLimit_HumanBytes(t *testing.T) {
	tests := []struct {
		bytes int64
		want  string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1 KB"},
		{1536, "1.5 KB"},
		{1048576, "1 MB"},
		{1572864, "1.5 MB"},
		{1073741824, "1 GB"},
		{1610612736, "1.5 GB"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			got := HumanBytes(tt.bytes)
			if got != tt.want {
				t.Errorf("HumanBytes(%d) = %q, want %q", tt.bytes, got, tt.want)
			}
		})
	}
}
