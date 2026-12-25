package store

import (
	"fmt"

	"github.com/argentumseven/gigaputty/internal/model"
)

const (
	cSafe   = "" // read only
	cChange = "warn"
	cNav    = "info"
)

func bar(id, name string, buttons ...model.Button) model.ButtonBar {
	for i := range buttons {
		buttons[i].ID = fmt.Sprintf("%s-%d", id, i+1)
		if buttons[i].Action == "" {
			buttons[i].Action = "send"
		}
	}
	return model.ButtonBar{ID: id, Name: name, Builtin: true, Buttons: buttons}
}

func b(label, value, color, tip string) model.Button {
	// These texts are fixed, so it is known which of them only look at something.
	ask := map[string]string{cSafe: "many", cNav: "many"}[color]
	return model.Button{Label: label, Value: value, Color: color, Tooltip: tip, Ask: ask}
}

// c makes a button for something the program does itself. The names are those of
// frontend/src/commands.ts.
func c(label, command, tip string) model.Button {
	return model.Button{Label: label, Action: "command", Value: command, Tooltip: tip}
}

// BuiltinBars returns the button bars shipped with the program. Nothing in them
// restarts, switches off, commits or deletes anything, or asks for more rights
// than the login has. Who wants such a button makes it.
func BuiltinBars() []model.ButtonBar {
	return []model.ButtonBar{
		bar("general", "General",
			c("Connect…", "open", "Type an address, or pick a session or a shell"),
			c("Reconnect", "connect", "Connect again after the session has ended"),
			c("Duplicate", "duplicate", "Open the same session a second time"),
			c("Split right", "split-right", ""),
			c("Split below", "split-below", ""),
			c("Find", "find", "Search the output"),
			c("Copy output", "copy-all", "Copy all of the output, not only what is on screen"),
			c("Clear", "clear", "Clear the screen and the history"),
			c("Log", "log", "Write the output to a file, or stop doing so"),
			c("Files", "files", "Copy files over the same connection"),
			c("Tunnels", "tunnels", "Forward ports"),
			c("Type into all", "broadcast", "What is typed goes to all tiles on screen"),
			c("Record", "record", "Make a button of what is typed"),
		),
		bar("cisco-ios", "Cisco IOS",
			b("Enable", `enable\r{{wait:[Pp]assword:}}{{enable}}\r`, cNav, "Enter privileged mode with the saved enable password"),
			b("No paging", `terminal length 0\r`, cNav, ""),
			b("Int brief", `show ip interface brief\r`, cSafe, ""),
			b("Int status", `show interfaces status\r`, cSafe, ""),
			b("Interface…", `show interfaces {{?Interface|Gi1/0/1}}\r`, cSafe, ""),
			b("Int errors", `show interfaces counters errors\r`, cSafe, ""),
			b("Log", `show logging\r`, cSafe, ""),
			b("CDP", `show cdp neighbors\r`, cSafe, ""),
			b("LLDP", `show lldp neighbors\r`, cSafe, ""),
			b("VLANs", `show vlan brief\r`, cSafe, ""),
			b("Trunks", `show interfaces trunk\r`, cSafe, ""),
			b("STP", `show spanning-tree\r`, cSafe, ""),
			b("Find MAC…", `show mac address-table | include {{?MAC, e.g. a1b2}}\r{{wait 5 or continue:(?<port>\b(?:Fa|Gi|Tw|Te|Fi|Twe|Fo|Hu|Eth|Po)\d\S*)}}{{if $port:.}}show interfaces {{$port}}\r{{end}}`, cSafe, "Find the port of a MAC address and show that port"),
			b("ARP…", `show ip arp | include {{?Address}}\r`, cSafe, ""),
			b("Routes", `show ip route\r`, cSafe, ""),
			b("OSPF", `show ip ospf neighbor\r`, cSafe, ""),
			b("BGP", `show ip bgp summary\r`, cSafe, ""),
			b("CPU", `show processes cpu sorted | exclude 0.00\r`, cSafe, ""),
			b("Inventory", `show inventory\r`, cSafe, ""),
			b("Version", `show version\r`, cSafe, ""),
			b("Config", `show running-config\r`, cSafe, ""),
			b("Int config…", `show running-config interface {{?Interface|Gi1/0/1}}\r`, cSafe, ""),
			b("Config diff", `show archive config differences nvram:startup-config system:running-config\r`, cSafe, "Unsaved changes"),
			b("Conf t", `configure terminal\r`, cChange, ""),
			b("Save", `write memory\r`, cChange, ""),
		),
		bar("juniper", "Juniper",
			b("No paging", `set cli screen-length 0\r`, cNav, ""),
			b("Interfaces", `show interfaces terse\r`, cSafe, ""),
			b("Descriptions", `show interfaces descriptions\r`, cSafe, ""),
			b("Alarms", `show system alarms\r`, cSafe, ""),
			b("Chassis", `show chassis hardware\r`, cSafe, ""),
			b("LLDP", `show lldp neighbors\r`, cSafe, ""),
			b("Routes", `show route summary\r`, cSafe, ""),
			b("BGP", `show bgp summary\r`, cSafe, ""),
			b("OSPF", `show ospf neighbor\r`, cSafe, ""),
			b("Log", `show log messages | last 50\r`, cSafe, ""),
			b("Config set", `show configuration | display set\r`, cSafe, ""),
			b("Configure", `configure\r`, cChange, ""),
			b("Compare", `show | compare\r`, cSafe, "Candidate changes"),
			b("Check", `commit check\r`, cSafe, ""),
		),
		bar("linux", "Linux, systemd",
			b("Overview", `hostnamectl; uptime; free -h; df -hT -x tmpfs -x devtmpfs\r`, cSafe, "Host, load, memory and disks"),
			b("Addresses", `ip -br address\r`, cSafe, ""),
			b("Routes", `ip route\r`, cSafe, ""),
			b("Listening", `ss -tulpn\r`, cSafe, "Listening ports. Linux names the processes of other users only to root"),
			b("Connections", `ss -tnp state established\r`, cSafe, ""),
			b("Failed units", `systemctl --failed\r`, cSafe, ""),
			b("Service…", `systemctl status {{?Unit|ssh}}\r`, cSafe, ""),
			b("Service log…", `journalctl -u {{?Unit|ssh}} -n 100 --no-pager\r`, cSafe, ""),
			b("Errors", `journalctl -p err -b -n 100 --no-pager\r`, cSafe, "Errors since boot"),
			b("Follow log…", `tail -F {{?File|/var/log/syslog}}\r`, cSafe, ""),
			b("Kernel", `journalctl -k -n 50 --no-pager\r`, cSafe, "The latest messages of the kernel"),
			b("Top memory", `ps -eo pid,user,%cpu,%mem,etime,args --sort=-%mem | head -n 20\r`, cSafe, ""),
			b("Top CPU", `ps -eo pid,user,%cpu,%mem,etime,args --sort=-%cpu | head -n 20\r`, cSafe, ""),
			b("Big folders", `du -xh --max-depth=1 {{?Folder|/var}} 2>/dev/null | sort -h | tail -n 20\r`, cSafe, "What this login cannot read is not counted"),
			b("Find text…", `grep -rniI --color=auto "{{?Text}}" {{?Folder|/etc}}\r`, cSafe, ""),
			b("Logins", `last -n 20; who\r`, cSafe, ""),
			b("Timers", `systemctl list-timers --all --no-pager\r`, cSafe, ""),
			b("Containers", `docker ps -a\r`, cSafe, ""),
		),
		// For OpenRC, System V init, runit and the like. The commands are those that
		// the small tools of BusyBox have as well.
		bar("linux-other", "Linux, other init",
			b("Init", `cat /proc/1/comm\r`, cSafe, "What starts the services of this system"),
			b("Overview", `uname -a; uptime; free -m; df -h\r`, cSafe, "System, load, memory and disks"),
			b("Addresses", `ip address\r`, cSafe, ""),
			b("Routes", `ip route\r`, cSafe, ""),
			b("Listening", `ss -tulpn 2>/dev/null || netstat -tulpn\r`, cSafe, "Listening ports. Linux names the processes of other users only to root"),
			b("Connections", `ss -tn 2>/dev/null || netstat -tn\r`, cSafe, ""),
			b("Services", `rc-status -a 2>/dev/null || service --status-all 2>/dev/null || sv status /var/service/*\r`, cSafe, "Of OpenRC, System V init or runit, whichever is there"),
			b("OpenRC…", `rc-service {{?Service|sshd}} status\r`, cSafe, "State of a service of OpenRC"),
			b("SysV…", `service {{?Service|ssh}} status\r`, cSafe, "State of a service of System V init"),
			b("runit…", `sv status {{?Service|sshd}}\r`, cSafe, "State of a service of runit"),
			b("Messages", `tail -n 100 /var/log/messages 2>/dev/null || tail -n 100 /var/log/syslog\r`, cSafe, "The latest of the system log"),
			b("Follow log…", `tail -F {{?File|/var/log/messages}}\r`, cSafe, ""),
			b("Kernel", `dmesg | tail -n 50\r`, cSafe, "The latest messages of the kernel. Some systems show them only to root"),
			b("Top", `top -b -n 1 | head -n 25\r`, cSafe, "What uses the processor most"),
			b("Big folders", `du -xk -d 1 {{?Folder|/var}} 2>/dev/null | sort -n | tail -n 20\r`, cSafe, "In KB. What this login cannot read is not counted"),
			b("Find text…", `grep -rniI "{{?Text}}" {{?Folder|/etc}}\r`, cSafe, ""),
			b("Logins", `last | head -n 20; who\r`, cSafe, ""),
			b("Cron", `crontab -l; ls /etc/cron.d /etc/periodic 2>/dev/null\r`, cSafe, "Jobs of this login, and the folders of the system"),
			b("Containers", `docker ps -a\r`, cSafe, ""),
		),
		bar("windows", "Windows",
			b("PowerShell", `powershell -NoLogo\r`, cNav, "Start PowerShell from cmd"),
			b("System", `Get-ComputerInfo -Property CsName,OsName,OsVersion,OsLastBootUpTime,CsTotalPhysicalMemory\r`, cSafe, ""),
			b("IP config", `ipconfig /all\r`, cSafe, ""),
			b("Listening", `Get-NetTCPConnection -State Listen | Sort-Object LocalPort | Format-Table LocalAddress,LocalPort,OwningProcess,@{n='Process';e={(Get-Process -Id $_.OwningProcess).ProcessName}}\r`, cSafe, ""),
			b("Test port…", `Test-NetConnection {{?Host}} -Port {{?Port|443}}\r`, cSafe, ""),
			b("Stopped auto", `Get-Service | Where-Object { $_.StartType -eq 'Automatic' -and $_.Status -ne 'Running' }\r`, cSafe, "Automatic services that are not running"),
			b("Service…", `Get-Service {{?Service}} | Format-List *\r`, cSafe, ""),
			b("System events", `Get-WinEvent -FilterHashtable @{LogName='System';Level=1,2,3} -MaxEvents 30 | Format-Table TimeCreated,LevelDisplayName,ProviderName,Message -Wrap\r`, cSafe, "Latest warnings and errors"),
			b("App events", `Get-WinEvent -FilterHashtable @{LogName='Application';Level=1,2,3} -MaxEvents 30 | Format-Table TimeCreated,LevelDisplayName,ProviderName,Message -Wrap\r`, cSafe, ""),
			b("Volumes", `Get-Volume\r`, cSafe, ""),
			b("Top memory", `Get-Process | Sort-Object WorkingSet64 -Descending | Select-Object -First 20 Id,ProcessName,CPU,@{n='MB';e={[int]($_.WorkingSet64/1MB)}}\r`, cSafe, ""),
			b("Updates", `Get-HotFix | Sort-Object InstalledOn -Descending | Select-Object -First 15\r`, cSafe, ""),
			b("Users", `quser\r`, cSafe, "Logged on users"),
			b("Policy result", `gpresult /r\r`, cSafe, ""),
			b("Policy update", `gpupdate /force\r`, cChange, ""),
		),
		bar("active-directory", "Active Directory",
			b("Replication", `repadmin /replsummary\r`, cSafe, ""),
			b("DC health", `dcdiag /q\r`, cSafe, "Only problems are listed"),
			b("Find DC", `nltest /dsgetdc:{{?Domain}}\r`, cSafe, ""),
			b("FSMO", `netdom query fsmo\r`, cSafe, ""),
			b("User…", `Get-ADUser {{?User}} -Properties LockedOut,Enabled,PasswordLastSet,LastLogonDate,MemberOf\r`, cSafe, ""),
			b("Locked out", `Search-ADAccount -LockedOut | Format-Table SamAccountName,LastLogonDate\r`, cSafe, ""),
			b("Group members…", `Get-ADGroupMember "{{?Group}}" | Format-Table SamAccountName,objectClass\r`, cSafe, ""),
			b("Stale computers", `Search-ADAccount -ComputersOnly -AccountInactive -TimeSpan 90.00:00:00 | Format-Table Name,LastLogonDate\r`, cSafe, ""),
			b("Time source", `w32tm /query /status\r`, cSafe, ""),
			b("Unlock…", `Unlock-ADAccount {{?User}}\r`, cChange, ""),
		),
	}
}
