//go:build !linux

package linux

import (
	"errors"
	"time"
)

// The module only runs on Linux. Elsewhere, only the demonstration uses it.

func kernel() string { return "" }

func space(string) (Space, error) { return Space{}, errors.New("not Linux") }

func uptime() (time.Duration, error) { return 0, errors.New("not Linux") }
