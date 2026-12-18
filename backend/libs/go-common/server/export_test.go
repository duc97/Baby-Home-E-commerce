package server

import "time"

// SetMaxConnAge shortens the connection age limit for a test and restores it afterwards.
func SetMaxConnAge(d time.Duration) (restore func()) {
	old := maxConnAge
	maxConnAge = d
	return func() { maxConnAge = old }
}
