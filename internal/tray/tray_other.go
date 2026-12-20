//go:build !windows && !linux

package tray

type Callbacks struct {
	OnShow func()
	OnQuit func()
}

type Controller struct{}

func Start(_ string, _ Callbacks) *Controller { return &Controller{} }
func (c *Controller) IsSupported() bool       { return false }
func (c *Controller) Notify(_, _ string)      {}
func (c *Controller) Stop()                   {}
