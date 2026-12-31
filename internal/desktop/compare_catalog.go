package desktop

import (
	"strings"

	"github.com/argentumseven/gigaputty/internal/model"
)

const (
	presetIOS   = "Cisco IOS / IOS XE"
	presetNX    = "Cisco NX-OS"
	presetXR    = "Cisco IOS XR"
	presetASA   = "Cisco ASA"
	presetJunos = "Juniper Junos"
	presetSRX   = "Juniper SRX"
	presetEOS   = "Arista EOS"
	presetLinux = "Linux"
	presetWin   = "Windows PowerShell"
	presetVRP   = "Huawei VRP / Comware"
	presetForti = "FortiGate"
	presetPAN   = "Palo Alto PAN-OS"
	presetVyOS  = "VyOS"
	presetAruba = "Aruba AOS-CX"
)

// The session detector supplies both a family and, when known, a more
// specific model. A user's current button bar can be unrelated to either.
func detectedPreset(t *tab) string {
	if t == nil {
		return ""
	}
	bar := t.info.Bar
	switch t.info.Detected {
	case "cisco-ios":
		switch bar {
		case "cisco-nxos":
			return presetNX
		case "cisco-iosxr":
			return presetXR
		}
		return presetIOS
	case "cisco-asa":
		if bar != "cisco-ftd" {
			return presetASA
		}
	case "juniper-junos":
		if bar == "juniper-srx" {
			return presetSRX
		}
		return presetJunos
	case "arista-eos":
		return presetEOS
	case "aruba-hpe":
		if bar == "aruba-cx" {
			return presetAruba
		}
	case "huawei-comware":
		return presetVRP
	case "fortinet-fortios":
		return presetForti
	case "paloalto-panos":
		return presetPAN
	case "vyos-frr":
		if bar == "vyos" {
			return presetVyOS
		}
	case "linux-admin":
		if bar != "general" { // BSD and other non-Linux shells share the rules.
			return presetLinux
		}
	case "windows-admin":
		s := t.info.Session
		if s.Protocol == model.ProtoLocal && s.Local.Command != "" {
			name := strings.ToLower(s.Local.Command)
			switch name[strings.LastIndexAny(name, "/\\")+1:] {
			case "pwsh", "pwsh.exe", "powershell", "powershell.exe":
			default:
				return ""
			}
		}
		return presetWin
	}
	return ""
}

// Put common starting points first in the unfiltered picker. Keep individual
// commands available alongside bundles so different platforms can be paired
// one line at a time. Each entry runs from the normal operational prompt.
var comparePresets = []comparePreset{
	{presetIOS, "Running configuration", "show running-config"},
	{presetJunos, "Configuration as set commands", "show configuration | display set | no-more"},
	{presetLinux, "Hosts file", "cat /etc/hosts"},
	{presetWin, "Network configuration", "Get-NetIPConfiguration\nGet-NetRoute"},
	{presetIOS, "Interfaces and VLANs", "show ip interface brief\nshow interfaces status\nshow vlan brief"},
	{presetJunos, "Interfaces and routes", "show interfaces terse | no-more\nshow route | no-more"},
	{presetLinux, "Addresses and routes", "ip -brief address\nip route show"},

	{presetIOS, "Startup configuration", "show startup-config"},
	{presetIOS, "Routing and neighbors", "show ip route\nshow ip arp"},
	{presetIOS, "IP interface summary", "show ip interface brief"},
	{presetIOS, "IPv6 interface summary", "show ipv6 interface brief"},
	{presetIOS, "Interface status", "show interfaces status"},
	{presetIOS, "Interface descriptions", "show interfaces description"},
	{presetIOS, "Interface errors", "show interfaces counters errors"},
	{presetIOS, "Trunk ports", "show interfaces trunk"},
	{presetIOS, "VLANs", "show vlan brief"},
	{presetIOS, "EtherChannel summary", "show etherchannel summary"},
	{presetIOS, "Spanning tree", "show spanning-tree summary"},
	{presetIOS, "MAC address table", "show mac address-table"},
	{presetIOS, "ARP table", "show ip arp"},
	{presetIOS, "CDP neighbors", "show cdp neighbors"},
	{presetIOS, "LLDP neighbors", "show lldp neighbors"},
	{presetIOS, "IPv4 routes", "show ip route"},
	{presetIOS, "IPv4 route summary", "show ip route summary"},
	{presetIOS, "IPv6 routes", "show ipv6 route"},
	{presetIOS, "VRFs", "show vrf"},
	{presetIOS, "BGP summary", "show ip bgp summary"},
	{presetIOS, "OSPF neighbors", "show ip ospf neighbor"},
	{presetIOS, "EIGRP neighbors", "show ip eigrp neighbors"},
	{presetIOS, "HSRP groups", "show standby brief"},
	{presetIOS, "Access lists", "show access-lists"},
	{presetIOS, "NTP status", "show ntp status"},
	{presetIOS, "Hardware inventory", "show inventory"},
	{presetIOS, "Software version", "show version"},

	{presetJunos, "Hierarchical configuration", "show configuration | no-more"},
	{presetJunos, "Interface configuration", "show configuration interfaces | display set | no-more"},
	{presetJunos, "Protocol configuration", "show configuration protocols | display set | no-more"},
	{presetJunos, "Routing policies", "show configuration policy-options | display set | no-more"},
	{presetJunos, "Interface summary", "show interfaces terse | no-more"},
	{presetJunos, "Interface descriptions", "show interfaces descriptions | no-more"},
	{presetJunos, "VLANs", "show vlans | no-more"},
	{presetJunos, "MAC address table", "show ethernet-switching table | no-more"},
	{presetJunos, "LACP interfaces", "show lacp interfaces | no-more"},
	{presetJunos, "Spanning tree", "show spanning-tree bridge | no-more"},
	{presetJunos, "ARP table", "show arp no-resolve | no-more"},
	{presetJunos, "LLDP neighbors", "show lldp neighbors | no-more"},
	{presetJunos, "Routing table", "show route | no-more"},
	{presetJunos, "Route summary", "show route summary | no-more"},
	{presetJunos, "Routing instances", "show route instance | no-more"},
	{presetJunos, "BGP summary", "show bgp summary | no-more"},
	{presetJunos, "OSPF neighbors", "show ospf neighbor | no-more"},
	{presetJunos, "IS-IS neighbors", "show isis adjacency | no-more"},
	{presetJunos, "System alarms", "show system alarms | no-more"},
	{presetJunos, "Chassis alarms", "show chassis alarms | no-more"},
	{presetJunos, "Hardware inventory", "show chassis hardware | no-more"},
	{presetJunos, "Software version", "show version | no-more"},
	{presetJunos, "Hardware and version", "show chassis hardware | no-more\nshow version | no-more"},
	{presetSRX, "Security zones", "show security zones | no-more"},
	{presetSRX, "Firewall policies", "show security policies | no-more"},
	{presetSRX, "Cluster status", "show chassis cluster status | no-more"},

	{presetLinux, "IP addresses", "ip -brief address"},
	{presetLinux, "Link state", "ip -brief link"},
	{presetLinux, "IPv4 routes", "ip route show"},
	{presetLinux, "IPv6 routes", "ip -6 route show"},
	{presetLinux, "Routing policy", "ip rule show"},
	{presetLinux, "ARP and IPv6 neighbors", "ip neigh show"},
	{presetLinux, "DNS resolver configuration", "cat /etc/resolv.conf"},
	{presetLinux, "Operating system and kernel", "cat /etc/os-release\nuname -r"},
	{presetLinux, "Operating system", "cat /etc/os-release"},
	{presetLinux, "Kernel version", "uname -r"},
	{presetLinux, "Disk usage", "df -h"},
	{presetLinux, "Block devices", "lsblk -o NAME,SIZE,TYPE,FSTYPE,MOUNTPOINT"},
	{presetLinux, "Memory usage", "free -h"},
	{presetLinux, "Running services", "systemctl list-units --type=service --state=running --no-pager --no-legend"},
	{presetLinux, "Enabled services", "systemctl list-unit-files --type=service --state=enabled --no-pager --no-legend"},

	{presetWin, "Hosts file", `Get-Content "$env:SystemRoot\System32\drivers\etc\hosts"`},
	{presetWin, "IP configuration", "Get-NetIPConfiguration"},
	{presetWin, "Network adapters", "Get-NetAdapter"},
	{presetWin, "IP addresses", "Get-NetIPAddress"},
	{presetWin, "Routing table", "Get-NetRoute"},
	{presetWin, "DNS servers", "Get-DnsClientServerAddress"},
	{presetWin, "ARP and IPv6 neighbors", "Get-NetNeighbor"},
	{presetWin, "Volumes", "Get-Volume"},
	{presetWin, "Services", "Get-Service"},
	{presetWin, "Installed updates", "Get-HotFix"},

	{presetNX, "Running configuration", "show running-config"},
	{presetNX, "Interface status", "show interface status"},
	{presetNX, "VLANs", "show vlan brief"},
	{presetNX, "Port channels", "show port-channel summary"},
	{presetNX, "vPC status", "show vpc brief"},
	{presetNX, "LLDP neighbors", "show lldp neighbors"},
	{presetNX, "IPv4 routes", "show ip route"},
	{presetNX, "BGP summary", "show bgp ipv4 unicast summary"},
	{presetNX, "OSPF neighbors", "show ip ospf neighbors"},
	{presetNX, "Software version", "show version"},
	{presetXR, "Running configuration", "show running-config"},
	{presetXR, "IPv4 interface summary", "show ipv4 interface brief"},
	{presetXR, "Interface descriptions", "show interfaces description"},
	{presetXR, "Routing table", "show route"},
	{presetXR, "BGP summary", "show bgp ipv4 unicast summary"},
	{presetXR, "OSPF neighbors", "show ospf neighbor"},
	{presetXR, "Software version", "show version"},
	{presetASA, "Running configuration", "show running-config"},
	{presetASA, "IPv4 interface summary", "show interface ip brief"},
	{presetASA, "Routing table", "show route"},
	{presetASA, "Failover status", "show failover"},

	{presetEOS, "Running configuration", "show running-config"},
	{presetEOS, "Interfaces and VLANs", "show ip interface brief\nshow interfaces status\nshow vlan brief"},
	{presetEOS, "Routing and neighbors", "show ip route\nshow ip arp"},
	{presetEOS, "IP interface summary", "show ip interface brief"},
	{presetEOS, "Interface status", "show interfaces status"},
	{presetEOS, "Interface descriptions", "show interfaces description"},
	{presetEOS, "VLANs", "show vlan brief"},
	{presetEOS, "MLAG status", "show mlag"},
	{presetEOS, "LLDP neighbors", "show lldp neighbors"},
	{presetEOS, "IPv4 routes", "show ip route"},
	{presetEOS, "ARP table", "show ip arp"},
	{presetEOS, "BGP summary", "show ip bgp summary"},
	{presetEOS, "Software version", "show version"},

	{presetAruba, "Running configuration", "show running-config"},
	{presetAruba, "Interface summary", "show interface brief"},
	{presetAruba, "VLANs", "show vlan"},
	{presetAruba, "Routing table", "show ip route"},
	{presetVRP, "Current configuration", "display current-configuration"},
	{presetVRP, "IP interface summary", "display ip interface brief"},
	{presetVRP, "Routing table", "display ip routing-table"},
	{presetVRP, "ARP table", "display arp"},
	{presetVRP, "Software version", "display version"},
	{presetForti, "Configuration", "show"},
	{presetForti, "System status", "get system status"},
	{presetForti, "Routing table", "get router info routing-table all"},
	{presetForti, "BGP summary", "get router info bgp summary"},
	{presetPAN, "Running configuration", "show config running"},
	{presetPAN, "System information", "show system info"},
	{presetPAN, "Routing table", "show routing route"},
	{presetPAN, "High availability", "show high-availability state"},
	{presetVyOS, "Configuration commands", "show configuration commands"},
	{presetVyOS, "Interfaces", "show interfaces"},
	{presetVyOS, "IPv4 routes", "show ip route"},
	{presetVyOS, "BGP summary", "show bgp summary"},
}
