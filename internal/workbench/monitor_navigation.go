// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"github.com/vivaui/viva/components"
	"pshell/internal/workbench/icons"
)

func (s *State) monitorPageOptions() [3]components.TabOption {
	m := s.messages.Monitor
	return [3]components.TabOption{{ID: hitMonitorOverview, Label: m.Overview, Icon: icons.Gauge}, {ID: hitMonitorDiskPage, Label: m.Disks, Icon: icons.HardDrive}, {ID: hitMonitorNetworkPage, Label: m.Network, Icon: icons.Wifi}}
}
