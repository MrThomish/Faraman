// Package modules lists the modules built into Planier. Adding a service means
// writing its package and adding one line here.
package modules

import (
	"github.com/MrThomish/planier/internal/module"
	"github.com/MrThomish/planier/internal/module/kea"
	"github.com/MrThomish/planier/internal/module/openvpn"
)

// Builtin maps the module type used in the configuration to its factory.
var Builtin = map[string]module.Factory{
	"kea-dhcp4": kea.New,
	"openvpn":   openvpn.New,
}
