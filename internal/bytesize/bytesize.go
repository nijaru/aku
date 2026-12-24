// Package bytesize formats byte counts for human-readable error details.
package bytesize

import "strconv"

// HumanBytes returns a human-readable byte count (e.g., "10 MB").
func HumanBytes(b int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)
	switch {
	case b >= GB:
		return format(b, GB, "GB")
	case b >= MB:
		return format(b, MB, "MB")
	case b >= KB:
		return format(b, KB, "KB")
	default:
		return strconv.FormatInt(b, 10) + " B"
	}
}

func format(n, unit int64, suffix string) string {
	if n%unit == 0 {
		return strconv.FormatInt(n/unit, 10) + " " + suffix
	}
	quo := n / unit
	rem := (n % unit * 10) / unit
	return strconv.FormatInt(quo, 10) + "." + strconv.FormatInt(rem, 10) + " " + suffix
}
