package http

import (
	"fmt"
	"math"
	"time"
)

const maxDurationSeconds = math.MaxInt64 / int64(time.Second)

func durationFromSeconds(seconds int64, field string) (time.Duration, error) {
	if seconds < 0 {
		return 0, fmt.Errorf("%s must not be negative", field)
	}
	if seconds > maxDurationSeconds {
		return 0, fmt.Errorf("%s is out of range", field)
	}
	return time.Duration(seconds) * time.Second, nil
}
