package macro

// HelpEntry explains one piece of macro syntax.
type HelpEntry struct {
	Syntax string `json:"syntax"`
	Text   string `json:"text"`
	// Example is a complete macro; Result describes what it does.
	Example string `json:"example,omitempty"`
	Result  string `json:"result,omitempty"`
}

// HelpSection groups related syntax.
type HelpSection struct {
	Title   string      `json:"title"`
	Entries []HelpEntry `json:"entries"`
}

// Help is the reference shown by the Help button of the editors. The tests
// parse every example.
func Help() []HelpSection {
	return []HelpSection{
		{"Before sending", []HelpEntry{
			{"Passwords", "A button never has a password, and never sends a saved one or the clipboard. Type it in the terminal when the device asks. A macro can wait for you.", `enable\r{{wait 60:#$}}terminal length 0\r`, "Sends enable, gives you 60 seconds to type the password, and goes on in privileged mode"},
			{"Several sessions", "Check every destination. A failed macro can have run some steps. A retry repeats the whole macro on the selected device and reads its current values.", "", ""},
			{"Slow consoles", "With the strict pace each command is compared with its echo before Enter. Keep the command and its Enter together.", "", ""},
		}},
		{"Keys", []HelpEntry{
			{`\r`, "Enter. Without it the text is typed but not sent off.", `show version\r`, "Types show version and presses Enter"},
			{`\n`, "New line (line feed). Most devices want \\r instead.", "", ""},
			{`\t  \b  \e`, "Tab, Backspace and Escape.", `\e:wq\r`, "Saves and leaves vi"},
			{`\x03`, "Any byte in hexadecimal. \\x03 is Ctrl+C, \\x1a is Ctrl+Z.", `\x03`, "Presses Ctrl+C"},
			{`\\`, "A backslash.", `dir C:\\Windows\r`, "Types dir C:\\Windows"},
			{`\p  {{sleep:500}}`, "Pause for a second, or for a number of milliseconds.", `show clock\r{{sleep:3000}}show clock\r`, "Waits 3 seconds between the two lines"},
			{`{{break}}`, "Send a break signal, for example to enter a boot loader.", "", ""},
		}},
		{"Values", []HelpEntry{
			{`{{username}}`, valueTexts["username"], `show users | include {{username}}\r`, "Shows where you are signed in"},
			{`{{host}}`, valueTexts["host"], `show ip interface brief | include {{host}}\r`, "Shows the interface that you are connected to"},
			{`{{port}}`, valueTexts["port"], "", ""},
			{`{{name}}`, valueTexts["name"], `copy running-config tftp://10.0.0.5/{{name}}.cfg\r`, "Names the file after the session"},
			{`{{date}}  {{time}}`, "Today's date and the time on this computer, as in 2026-03-09 and 14:05:00.", `copy running-config flash:backup-{{date}}.cfg\r`, "Names the file after today"},
			{`{{selection}}`, valueTexts["selection"], `show interfaces {{selection}}\r`, "Shows the interface you selected"},
			{`{{snippet:Name}}`, "The text of a saved snippet, with its own tags.", "", ""},
		}},
		{"Ask", []HelpEntry{
			{`{{?Label}}`, "Ask for a value before anything is sent. The same label is asked once.", `show vlan id {{?VLAN}}\r`, "Asks for VLAN"},
			{`{{?Label|default}}`, "Ask, with an answer already filled in.", `ping {{?Address|10.0.0.1}}\r`, "Suggests 10.0.0.1"},
			{`{{?Label|a|b|c}}`, "Pick from a list. The first entry is preselected.", `speed {{?Speed|auto|100|1000}}\r`, "Offers auto, 100 and 1000"},
			{`{{?Label /pattern/}}`, "Accept only an answer that matches the whole pattern.", `vlan {{?VLAN /\d{1,4}/|10}}\r`, "Refuses anything but 1 to 4 digits"},
			{`{{?!Label}}`, "Ask for something secret. You see dots, and it is not kept. It is sent only when the device asks for a password and hides the answer. Anywhere else the macro stops and it is not sent.", `enable\r{{?!Enable password}}\r`, "Asks you for the password each time and keeps nothing"},
		}},
		{"Output", []HelpEntry{
			{`{{wait:pattern}}`, "Wait until the output matches. Stops the macro after 30 seconds. {{?!Label}} waits by itself.", `copy run start\r{{wait:\?}}\r`, "Confirms once the device asks"},
			{`{{wait 90:pattern}}`, "Wait with your own limit in seconds.", `show tech-support\r{{wait 90:#$}}show clock\r`, "Gives the device 90 seconds to come back to its prompt"},
			{`{{wait 5 or continue:pattern}}`, "Carry on when nothing matches in time.", `\r{{wait 2 or continue:#$}}show clock\r`, "Goes on after 2 seconds at most"},
			{`(?<name>…)  {{$name}}`, "Capture the part of a pattern in brackets and use it later.", `show mac address-table | include {{?MAC}}\r{{wait:(?<port>Gi\S+)}}show interfaces {{$port}}\r`, "Finds the port of a MAC address, then shows that port"},
			{`{{$0}}  {{$1}}`, "The whole match, or the first brackets without a name.", `show clock\r{{wait:(\d+:\d+)}}! it is {{$1}}\r`, "Repeats the time the device printed"},
		}},
		{"If and else", []HelpEntry{
			{`{{if:pattern}}…{{else}}…{{end}}`, "Test the output since the text sent before the last wait. The else part is optional.", `show ip ospf\r{{wait:#$}}{{if:not enabled}}! no OSPF\r{{else}}show ip ospf neighbor\r{{end}}`, "Shows neighbors only where OSPF runs"},
			{`{{if $name:pattern}}`, "Test a captured value. {{if $name:.}} asks whether there is one.", `show interfaces status | include err-disabled\r{{wait 5 or continue:^(?<port>Gi\S+)}}{{if $port:.}}show interfaces {{$port}}\r{{end}}`, "Shows the first port that was turned off by an error, if there is one"},
			{`{{if ?Label:pattern}}`, "Test an answer.", `show {{?Show|ip route|interfaces}}{{if ?Show:interfaces}} description{{end}}\r`, "Sends show ip route, or show interfaces description"},
		}},
		{"Repeat", []HelpEntry{
			{`{{for name:1-24}}…{{end}}`, "Repeat for every number of a range. {{$name}} is the current one.", `{{for port:1-24}}show interfaces Gi1/0/{{$port}}\r{{end}}`, "Shows 24 ports"},
			{`{{for name:a,b,5-8}}`, "Lists, ranges and prefixes can be mixed: Gi1/0/1-4 Te1/1/1.", `{{for v:10,20,30-32}}vlan {{$v}}\r{{end}}`, "Creates VLANs 10, 20, 30, 31 and 32"},
			{`{{for name:{{?Label}}}}`, "Ask for the list.", `{{for port:{{?Ports|Gi1/0/1-4}}}}show interfaces {{$port}}\r{{end}}`, "Asks which ports to show"},
		}},
		{"Patterns", []HelpEntry{
			{`.  \d  \s  \S`, "Any character, a digit, a blank, anything but a blank.", "", ""},
			{`*  +  ?  {2,4}`, "Any number, at least one, at most one, two to four of what stands before.", "", ""},
			{`^  $  \b`, "Start of a line, end of a line, edge of a word. #$ is a prompt that ends in #, also with a blank after it.", "", ""},
			{`[abc]  (a|b)`, "One of these characters, or one of these words.", "", ""},
			{`\.  \?  \(`, "Put a backslash before a special character to mean the character itself.", "", ""},
			{`(?-i:Gi)`, "Capitals do not matter unless you write it like this.", "", ""},
		}},
	}
}
