//go:build linux

package tray

import (
	"fmt"
	"os"
	"sync"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	sniObjectPath  = dbus.ObjectPath("/StatusNotifierItem")
	menuObjectPath = dbus.ObjectPath("/MenuBar")

	sniInterface   = "org.kde.StatusNotifierItem"
	sniWatcherName = "org.kde.StatusNotifierWatcher"
	sniWatcherPath = dbus.ObjectPath("/StatusNotifierWatcher")
	menuInterface  = "com.canonical.dbusmenu"

	menuItemOpen = int32(1)
	menuItemQuit = int32(2)
)

// Callbacks invoked when the user interacts with the Linux StatusNotifierItem tray icon.
type Callbacks struct {
	OnShow func()
	OnQuit func()
}

// Controller manages a zero-CGO Linux system tray icon via D-Bus StatusNotifierItem.
type Controller struct {
	mu        sync.Mutex
	conn      *dbus.Conn
	busName   string
	supported bool
	cb        Callbacks
}

type sniItem struct {
	ctrl *Controller
}

func (s *sniItem) Activate(_ int32, _ int32) *dbus.Error {
	if s.ctrl.cb.OnShow != nil {
		go s.ctrl.cb.OnShow()
	}
	return nil
}

func (s *sniItem) SecondaryActivate(_ int32, _ int32) *dbus.Error {
	return s.Activate(0, 0)
}

func (s *sniItem) ContextMenu(_ int32, _ int32) *dbus.Error {
	return nil
}

func (s *sniItem) Scroll(_ int32, _ string) *dbus.Error {
	return nil
}

type dbusMenuLayout struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type dbusMenu struct {
	ctrl *Controller
}

func (m *dbusMenu) GetLayout(parentID int32, _ int32, _ []string) (uint32, dbusMenuLayout, *dbus.Error) {
	if parentID != 0 {
		return 1, dbusMenuLayout{ID: parentID, Props: map[string]dbus.Variant{}}, nil
	}
	openItem := dbusMenuLayout{
		ID: menuItemOpen,
		Props: map[string]dbus.Variant{
			"label":   dbus.MakeVariant("Abrir CraftDeck"),
			"enabled": dbus.MakeVariant(true),
			"visible": dbus.MakeVariant(true),
		},
		Children: []dbus.Variant{},
	}
	sepItem := dbusMenuLayout{
		ID: 10,
		Props: map[string]dbus.Variant{
			"type":    dbus.MakeVariant("separator"),
			"visible": dbus.MakeVariant(true),
		},
		Children: []dbus.Variant{},
	}
	quitItem := dbusMenuLayout{
		ID: menuItemQuit,
		Props: map[string]dbus.Variant{
			"label":   dbus.MakeVariant("Detener servidores y salir"),
			"enabled": dbus.MakeVariant(true),
			"visible": dbus.MakeVariant(true),
		},
		Children: []dbus.Variant{},
	}
	root := dbusMenuLayout{
		ID: 0,
		Props: map[string]dbus.Variant{
			"children-display": dbus.MakeVariant("submenu"),
		},
		Children: []dbus.Variant{
			dbus.MakeVariant(openItem),
			dbus.MakeVariant(sepItem),
			dbus.MakeVariant(quitItem),
		},
	}
	return 1, root, nil
}

func (m *dbusMenu) GetGroupProperties(ids []int32, _ []string) ([]struct {
	ID    int32
	Props map[string]dbus.Variant
}, *dbus.Error) {
	out := make([]struct {
		ID    int32
		Props map[string]dbus.Variant
	}, 0, len(ids))
	for _, id := range ids {
		switch id {
		case menuItemOpen:
			out = append(out, struct {
				ID    int32
				Props map[string]dbus.Variant
			}{ID: id, Props: map[string]dbus.Variant{"label": dbus.MakeVariant("Abrir CraftDeck"), "enabled": dbus.MakeVariant(true), "visible": dbus.MakeVariant(true)}})
		case menuItemQuit:
			out = append(out, struct {
				ID    int32
				Props map[string]dbus.Variant
			}{ID: id, Props: map[string]dbus.Variant{"label": dbus.MakeVariant("Detener servidores y salir"), "enabled": dbus.MakeVariant(true), "visible": dbus.MakeVariant(true)}})
		}
	}
	return out, nil
}

func (m *dbusMenu) Event(id int32, eventID string, _ dbus.Variant, _ uint32) *dbus.Error {
	if eventID != "clicked" {
		return nil
	}
	switch id {
	case menuItemOpen:
		if m.ctrl.cb.OnShow != nil {
			go m.ctrl.cb.OnShow()
		}
	case menuItemQuit:
		if m.ctrl.cb.OnQuit != nil {
			go m.ctrl.cb.OnQuit()
		}
	}
	return nil
}

func (m *dbusMenu) AboutToShow(_ int32) (bool, *dbus.Error) {
	return false, nil
}

// Start registers a StatusNotifierItem on the session D-Bus if a watcher exists (KDE/XFCE/Cinnamon/Hyprland/GNOME+AppIndicator).
// When no tray watcher is present, IsSupported() returns false so the app safely confirms before closing instead of hiding blindly.
func Start(tooltip string, cb Callbacks) *Controller {
	c := &Controller{cb: cb}

	conn, err := dbus.SessionBus()
	if err != nil {
		return c
	}

	var hasWatcher bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, sniWatcherName).Store(&hasWatcher); err != nil || !hasWatcher {
		c.mu.Lock()
		c.conn = conn
		c.mu.Unlock()
		return c
	}

	busName := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	reply, err := conn.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		c.mu.Lock()
		c.conn = conn
		c.mu.Unlock()
		return c
	}

	item := &sniItem{ctrl: c}
	menu := &dbusMenu{ctrl: c}

	if err := conn.Export(item, sniObjectPath, sniInterface); err != nil {
		_ = conn.Close()
		return c
	}
	if err := conn.Export(menu, menuObjectPath, menuInterface); err != nil {
		_ = conn.Close()
		return c
	}

	propsSpec := map[string]map[string]*prop.Prop{
		sniInterface: {
			"Category":   {Value: "ApplicationStatus", Writable: false, Emit: prop.EmitTrue},
			"Id":         {Value: "craftdeck", Writable: false, Emit: prop.EmitTrue},
			"Title":      {Value: tooltip, Writable: false, Emit: prop.EmitTrue},
			"Status":     {Value: "Active", Writable: false, Emit: prop.EmitTrue},
			"IconName":   {Value: "craftdeck", Writable: false, Emit: prop.EmitTrue},
			"ItemIsMenu": {Value: false, Writable: false, Emit: prop.EmitTrue},
			"Menu":       {Value: menuObjectPath, Writable: false, Emit: prop.EmitTrue},
			"ToolTip": {
				Value: struct {
					IconName string
					IconPix  []struct {
						Width  int32
						Height int32
						Data   []byte
					}
					Title       string
					Description string
				}{
					IconName:    "craftdeck",
					Title:       "CraftDeck",
					Description: tooltip,
				},
				Writable: false,
				Emit:     prop.EmitTrue,
			},
		},
		menuInterface: {
			"Version":       {Value: uint32(3), Writable: false, Emit: prop.EmitTrue},
			"TextDirection": {Value: "ltr", Writable: false, Emit: prop.EmitTrue},
			"Status":        {Value: "normal", Writable: false, Emit: prop.EmitTrue},
		},
	}

	props, err := prop.Export(conn, sniObjectPath, map[string]map[string]*prop.Prop{
		sniInterface: propsSpec[sniInterface],
	})
	if err != nil {
		_ = conn.Close()
		return c
	}
	_ = props
	if _, err := prop.Export(conn, menuObjectPath, map[string]map[string]*prop.Prop{
		menuInterface: propsSpec[menuInterface],
	}); err != nil {
		_ = conn.Close()
		return c
	}

	sniIntrospect := &introspect.Node{
		Name: string(sniObjectPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{
				Name: sniInterface,
				Methods: []introspect.Method{
					{Name: "Activate", Args: []introspect.Arg{{Name: "x", Type: "i", Direction: "in"}, {Name: "y", Type: "i", Direction: "in"}}},
					{Name: "SecondaryActivate", Args: []introspect.Arg{{Name: "x", Type: "i", Direction: "in"}, {Name: "y", Type: "i", Direction: "in"}}},
					{Name: "ContextMenu", Args: []introspect.Arg{{Name: "x", Type: "i", Direction: "in"}, {Name: "y", Type: "i", Direction: "in"}}},
					{Name: "Scroll", Args: []introspect.Arg{{Name: "delta", Type: "i", Direction: "in"}, {Name: "orientation", Type: "s", Direction: "in"}}},
				},
				Properties: []introspect.Property{
					{Name: "Category", Type: "s", Access: "read"},
					{Name: "Id", Type: "s", Access: "read"},
					{Name: "Title", Type: "s", Access: "read"},
					{Name: "Status", Type: "s", Access: "read"},
					{Name: "IconName", Type: "s", Access: "read"},
					{Name: "ItemIsMenu", Type: "b", Access: "read"},
					{Name: "Menu", Type: "o", Access: "read"},
				},
			},
		},
	}
	_ = conn.Export(introspect.NewIntrospectable(sniIntrospect), sniObjectPath, "org.freedesktop.DBus.Introspectable")

	menuIntrospect := &introspect.Node{
		Name: string(menuObjectPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{
				Name: menuInterface,
				Methods: []introspect.Method{
					{
						Name: "GetLayout",
						Args: []introspect.Arg{
							{Name: "parentId", Type: "i", Direction: "in"},
							{Name: "recursionDepth", Type: "i", Direction: "in"},
							{Name: "propertyNames", Type: "as", Direction: "in"},
							{Name: "revision", Type: "u", Direction: "out"},
							{Name: "layout", Type: "(ia{sv}av)", Direction: "out"},
						},
					},
					{
						Name: "GetGroupProperties",
						Args: []introspect.Arg{
							{Name: "ids", Type: "ai", Direction: "in"},
							{Name: "propertyNames", Type: "as", Direction: "in"},
							{Name: "properties", Type: "a(ia{sv})", Direction: "out"},
						},
					},
					{
						Name: "Event",
						Args: []introspect.Arg{
							{Name: "id", Type: "i", Direction: "in"},
							{Name: "eventId", Type: "s", Direction: "in"},
							{Name: "data", Type: "v", Direction: "in"},
							{Name: "timestamp", Type: "u", Direction: "in"},
						},
					},
					{
						Name: "AboutToShow",
						Args: []introspect.Arg{
							{Name: "id", Type: "i", Direction: "in"},
							{Name: "needUpdate", Type: "b", Direction: "out"},
						},
					},
				},
			},
		},
	}
	_ = conn.Export(introspect.NewIntrospectable(menuIntrospect), menuObjectPath, "org.freedesktop.DBus.Introspectable")

	watcher := conn.Object(sniWatcherName, sniWatcherPath)
	if err := watcher.Call(sniWatcherName+".RegisterStatusNotifierItem", 0, busName).Err; err != nil {
		c.mu.Lock()
		c.conn = conn
		c.busName = busName
		c.mu.Unlock()
		return c
	}

	c.mu.Lock()
	c.conn = conn
	c.busName = busName
	c.supported = true
	c.mu.Unlock()
	return c
}

// IsSupported reports whether a StatusNotifierItem tray icon is actively registered on the desktop session.
func (c *Controller) IsSupported() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.supported
}

// Notify sends a desktop notification via org.freedesktop.Notifications over D-Bus.
func (c *Controller) Notify(title, message string) {
	if c == nil || message == "" {
		return
	}
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return
	}
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	_ = obj.Call(
		"org.freedesktop.Notifications.Notify",
		0,
		"CraftDeck",
		uint32(0),
		"craftdeck",
		title,
		message,
		[]string{},
		map[string]dbus.Variant{},
		int32(5000),
	).Err
}

// Stop releases the D-Bus registration and closes the session connection.
func (c *Controller) Stop() {
	if c == nil {
		return
	}
	c.mu.Lock()
	conn := c.conn
	busName := c.busName
	c.conn = nil
	c.busName = ""
	c.supported = false
	c.mu.Unlock()

	if conn != nil {
		if busName != "" {
			_, _ = conn.ReleaseName(busName)
		}
		_ = conn.Close()
	}
}
