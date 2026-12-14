//go:build !windows

package tray

type Callbacks struct {
	OnShow func()
	OnQuit func()
}

type Controller struct{}

func Start(_ string, _ Callbacks) *Controller { return &Controller{} }
func (c *Controller) Stop()                   {}
