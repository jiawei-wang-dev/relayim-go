package redpacket

import (
	"errors"
	"math/rand"
	"strconv"
	"strings"
)

var ErrInvalidAmount = errors.New("red packet amount is invalid")

func ParseCents(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") {
		return 0, ErrInvalidAmount
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, ErrInvalidAmount
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, ErrInvalidAmount
	}
	fraction := "00"
	if len(parts) == 2 {
		if len(parts[1]) < 1 || len(parts[1]) > 2 {
			return 0, ErrInvalidAmount
		}
		fraction = parts[1] + strings.Repeat("0", 2-len(parts[1]))
	}
	cents, err := strconv.ParseInt(fraction, 10, 64)
	if err != nil || whole > (1<<63-1-cents)/100 {
		return 0, ErrInvalidAmount
	}
	total := whole*100 + cents
	if total <= 0 {
		return 0, ErrInvalidAmount
	}
	return total, nil
}
func FormatCents(value int64) string {
	if value < 0 {
		return "-" + FormatCents(-value)
	}
	return strconv.FormatInt(value/100, 10) + "." + leftPad2(value%100)
}
func leftPad2(value int64) string {
	if value < 10 {
		return "0" + strconv.FormatInt(value, 10)
	}
	return strconv.FormatInt(value, 10)
}

func AllocateNormal(total int64, count int) ([]int64, error) {
	if total <= 0 || count <= 0 || int64(count) > total {
		return nil, ErrInvalidAmount
	}
	base, remainder := total/int64(count), total%int64(count)
	result := make([]int64, count)
	for index := range result {
		result[index] = base
		if int64(index) < remainder {
			result[index]++
		}
	}
	return result, nil
}

type Int63nSource interface{ Int63n(int64) int64 }

func AllocateLucky(total int64, count int, source Int63nSource) ([]int64, error) {
	if total <= 0 || count <= 0 || int64(count) > total || source == nil {
		return nil, ErrInvalidAmount
	}
	result := make([]int64, 0, count)
	remaining := total
	for left := count; left > 1; left-- {
		maximum := remaining - int64(left-1)
		amount := int64(1)
		if maximum > 1 {
			amount = 1 + source.Int63n(maximum)
		}
		result = append(result, amount)
		remaining -= amount
	}
	result = append(result, remaining)
	return result, nil
}
func NewRandom(seed int64) *rand.Rand { return rand.New(rand.NewSource(seed)) }
