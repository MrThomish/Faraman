package linux

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/MrThomish/faraman/internal/contract"
)

// ethernet is ARPHRD_ETHER in if_arp.h of the kernel. Wi-Fi has the same type, a
// tunnel such as WireGuard another one.
const ethernet = "1"

// cards gives the addresses under which the network knows the machine. See
// Documentation/ABI/testing/sysfs-class-net in the sources of the kernel. Docker
// and others add cards that only exist inside the machine, some of them with the
// same address everywhere: those are left out.
func (r *reader) cards() []string {
	inside, _ := r.exists("/run/systemd/container")
	out := []string{}
	for _, dir := range r.glob("/sys/class/net/*") {
		name := filepath.Base(dir)
		if r.about(name, "type") != ethernet || !r.real(name, 0) && !(inside && r.given(name)) {
			continue
		}
		mac := strings.ToLower(r.about(name, "address"))
		if contract.ValidMAC(mac) && strings.Trim(mac, "0:") != "" && !slices.Contains(out, mac) && len(out) < contract.MaxCards {
			out = append(out, mac)
		}
	}
	return out
}

// about reads one thing that the kernel says of a card.
func (r *reader) about(name, what string) string {
	raw, err := r.readFile("/sys/class/net/" + name + "/" + what)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// real tells a card that a driver runs, also in a virtual machine, and a bridge
// or a group that holds one: it can have an address of its own.
func (r *reader) real(name string, depth int) bool {
	if ok, _ := r.exists("/sys/class/net/" + name + "/device"); ok {
		return true
	}
	return depth < 3 && slices.ContainsFunc(r.glob("/sys/class/net/"+name+"/lower_*"), func(path string) bool {
		return r.real(strings.TrimPrefix(filepath.Base(path), "lower_"), depth+1)
	})
}

// given tells a card that a container got from its host, where its other end is.
// The ends of containers started in this one are attached to something here.
// Each side counts its cards apart: if both gave the same number by chance, the
// card is left out, because nothing else tells it from one that leads nowhere.
func (r *reader) given(name string) bool {
	own, other := r.about(name, "ifindex"), r.about(name, "iflink")
	attached, _ := r.exists("/sys/class/net/" + name + "/master")
	return own != "" && other != "" && own != other && !attached
}
