package redpacket

import (
	"math/rand"
	"testing"
)

func TestParseAndFormatCentsWithoutFloat(t *testing.T) {
	cases := map[string]int64{"0.01": 1, "1": 100, "12.3": 1230, "999.99": 99999}
	for raw, want := range cases {
		got, err := ParseCents(raw)
		if err != nil || got != want || FormatCents(got) == "" {
			t.Fatalf("%s => %d err=%v", raw, got, err)
		}
	}
	for _, raw := range []string{"", "0", ".1", "1.234", "-1", "NaN"} {
		if _, err := ParseCents(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
func TestNormalAllocationExactDeterministicRemainder(t *testing.T) {
	amounts, err := AllocateNormal(10, 3)
	if err != nil {
		t.Fatal(err)
	}
	assertAllocation(t, amounts, 10, 3)
	if amounts[0] != 4 || amounts[1] != 3 || amounts[2] != 3 {
		t.Fatalf("amounts=%v", amounts)
	}
}
func TestLuckyAllocationBoundaryAndProperties(t *testing.T) {
	for _, test := range []struct {
		total int64
		count int
	}{{1, 1}, {5, 5}, {6, 5}, {1000000, 100}} {
		amounts, err := AllocateLucky(test.total, test.count, rand.New(rand.NewSource(7)))
		if err != nil {
			t.Fatal(err)
		}
		assertAllocation(t, amounts, test.total, test.count)
	}
	source := rand.New(rand.NewSource(42))
	for iteration := 0; iteration < 2000; iteration++ {
		count := 1 + source.Intn(100)
		total := int64(count) + source.Int63n(100000)
		amounts, err := AllocateLucky(total, count, source)
		if err != nil {
			t.Fatal(err)
		}
		assertAllocation(t, amounts, total, count)
	}
}
func assertAllocation(t *testing.T, amounts []int64, total int64, count int) {
	t.Helper()
	if len(amounts) != count {
		t.Fatalf("len=%d", len(amounts))
	}
	var sum int64
	for _, amount := range amounts {
		if amount < 1 {
			t.Fatalf("amount=%d", amount)
		}
		sum += amount
	}
	if sum != total {
		t.Fatalf("sum=%d total=%d", sum, total)
	}
}
