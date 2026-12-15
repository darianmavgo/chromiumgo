package css

import "strconv"
import "strings"

// Unit is how a length is stored before layout resolves it.
type Unit uint8

const (
	UnitAuto Unit = iota
	UnitPx
	UnitPercent
	UnitEm
	UnitNumber // unitless multiplier, used for line-height
)

// Length is an unresolved CSS length.
type Length struct {
	Unit  Unit
	Value float64
}

// Resolve converts l to pixels. percentBase is the containing-block size;
// pass a negative percentBase when a percentage cannot be resolved.
// UnitNumber resolves to Value itself (not pixels).
func Resolve(l Length, fontSize, percentBase float64) (float64, bool) {
	switch l.Unit {
	case UnitPx:
		return l.Value, true
	case UnitEm:
		return l.Value * fontSize, true
	case UnitPercent:
		if percentBase < 0 {
			return 0, false
		}
		return l.Value * percentBase / 100, true
	case UnitNumber:
		return l.Value, true
	default:
		return 0, false
	}
}

func parseLen(s string) (Length, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "auto":
		if s == "auto" {
			return Length{Unit: UnitAuto}, true
		}
		return Length{}, false
	case "0":
		return Length{Unit: UnitPx}, true
	}
	switch {
	case strings.HasSuffix(s, "px"):
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
		if err != nil {
			return Length{}, false
		}
		return Length{Unit: UnitPx, Value: v}, true
	case strings.HasSuffix(s, "em"):
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "em"), 64)
		if err != nil {
			return Length{}, false
		}
		return Length{Unit: UnitEm, Value: v}, true
	case strings.HasSuffix(s, "%"):
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err != nil {
			return Length{}, false
		}
		return Length{Unit: UnitPercent, Value: v}, true
	default:
		return Length{}, false
	}
}
