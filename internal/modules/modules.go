// Package modules lists the modules built into Faraman. Adding a service means
// writing its package and adding one line here.
package modules

import (
	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/module/chrony"
	"github.com/MrThomish/faraman/internal/module/kea"
	"github.com/MrThomish/faraman/internal/module/linux"
	"github.com/MrThomish/faraman/internal/module/openvpn"
	"github.com/MrThomish/faraman/internal/module/proxmox"
	"github.com/MrThomish/faraman/internal/module/wireguard"
)

// Builtin maps the module type used in the configuration to its factory.
var Builtin = map[string]module.Factory{
	"chrony":    chrony.New,
	"kea-dhcp4": kea.New,
	"openvpn":   openvpn.New,
	"linux":     linux.New,
	"proxmox":   proxmox.New,
	"wireguard": wireguard.New,
}
