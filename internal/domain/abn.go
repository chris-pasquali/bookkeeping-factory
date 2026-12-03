package domain

import (
	"strconv"
	"strings"
	"unicode"
)

// ABN weights per ABR algorithm.
var abnWeights = []int{10, 1, 3, 5, 7, 9, 11, 13, 15, 17, 19}

// NormaliseABN strips spaces and non-digits.
func NormaliseABN(abn string) string {
	var b strings.Builder
	for _, r := range abn {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ValidABN reports whether abn passes the ABR checksum.
func ValidABN(abn string) bool {
	digits := NormaliseABN(abn)
	if len(digits) != 11 || digits[0] == '0' {
		return false
	}
	nums := make([]int, 11)
	for i, c := range digits {
		n, err := strconv.Atoi(string(c))
		if err != nil {
			return false
		}
		nums[i] = n
	}
	nums[0]--
	sum := 0
	for i, w := range abnWeights {
		sum += nums[i] * w
	}
	return sum%89 == 0
}
