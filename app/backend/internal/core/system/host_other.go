//go:build !linux

package system

// NewHost returns a monitor with no host metrics on platforms without procfs support.
func NewHost() *Monitor {
	return &Monitor{}
}
