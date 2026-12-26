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
			{"Console input", "Strict mode checks the full echo before Enter. Keep the command and Enter together. A hidden answer or a separate Enter can stop an unattended macro. Check the prompt before retrying.", "", ""},
			{"Broadcast", "Check every destination. A failed macro can have run some steps. A retry repeats the whole macro on the selected device and reads its current values.", "", ""},
			{"Secrets", "Saved button and snippet text is readable in the profile. Use credential placeholders. Only send them to a verified host. Private mode does not erase the remote device’s history.", "", ""},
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
			{`{{username}} {{password}} {{enable}}`, "Sign-in details of the session.", `enable\r{{wait:assword}}{{enable}}\r`, "Enters privileged mode"},
			{`{{host}} {{port}} {{name}}`, "Address, port and name of the session. {{session}} is the name as well.", `ping {{host}}\r`, "Pings the device of this session"},
			{`{{date}} {{time}}`, "Today's date and the time now.", `copy run flash:backup-{{date}}.cfg\r`, "Names the file after today"},
			{`{{clipboard}} {{selection}}`, "What you copied, or what is selected in the terminal.", `show interfaces {{selection}}\r`, "Shows the interface you selected"},
			{`{{snippet:Name}}`, "Insert a saved snippet.", "", ""},
		}},
		{"Ask", []HelpEntry{
			{`{{?Label}}`, "Ask for a value before anything is sent. The same label is asked once.", `show vlan id {{?VLAN}}\r`, "Asks for VLAN"},
			{`{{?Label|default}}`, "Ask, with an answer already filled in.", `ping {{?Address|10.0.0.1}}\r`, "Suggests 10.0.0.1"},
			{`{{?Label|a|b|c}}`, "Pick from a list. The first entry is preselected.", `speed {{?Speed|auto|100|1000}}\r`, "Offers auto, 100 and 1000"},
			{`{{?Label /pattern/}}`, "Accept only an answer that matches the whole pattern.", `vlan {{?VLAN /\d{1,4}/|10}}\r`, "Refuses anything but 1 to 4 digits"},
			{`{{?!Label}}`, "Hide what is typed.", `{{?!New password}}\r`, "Shows dots while typing"},
		}},
		{"Output", []HelpEntry{
			{`{{wait:pattern}}`, "Wait until the output matches. Stops the macro after 30 seconds.", `copy run start\r{{wait:\?}}\r`, "Confirms once the device asks"},
			{`{{wait 90:pattern}}`, "Wait with your own limit in seconds.", `show tech-support\r{{wait 90:#}}show clock\r`, "Gives the device 90 seconds"},
			{`{{wait 5 or continue:pattern}}`, "Carry on when nothing matches in time.", `\r{{wait 2 or continue:#}}show clock\r`, "Goes on after 2 seconds at most"},
			{`(?<name>…)  {{$name}}`, "Capture the part of a pattern in brackets and use it later.", `show mac address-table | include {{?MAC}}\r{{wait:(?<port>Gi\S+)}}show interfaces {{$port}}\r`, "Finds the port of a MAC address, then shows that port"},
			{`{{$0}}  {{$1}}`, "The whole match, or the first brackets without a name.", `show clock\r{{wait:(\d+:\d+)}}! it is {{$1}}\r`, "Repeats the time the device printed"},
		}},
		{"If and else", []HelpEntry{
			{`{{if:pattern}}…{{else}}…{{end}}`, "Test the output since the text sent before the last wait. The else part is optional.", `show ip ospf\r{{wait:#}}{{if:not enabled}}! no OSPF\r{{else}}show ip ospf neighbor\r{{end}}`, "Shows neighbors only where OSPF runs"},
			{`{{if $name:pattern}}`, "Test a captured value. {{if $name:.}} asks whether there is one.", `{{wait 5 or continue:(?<port>Gi\S+)}}{{if $port:.}}show interfaces {{$port}}\r{{end}}`, "Does nothing when no port was found"},
			{`{{if ?Label:pattern}}`, "Test an answer.", `show ip route{{?Which|all|static}}{{if ?Which:static}} static{{end}}\r`, "Adds a word for static"},
		}},
		{"Repeat", []HelpEntry{
			{`{{for name:1-24}}…{{end}}`, "Repeat for every number of a range. {{$name}} is the current one.", `{{for port:1-24}}show interfaces Gi1/0/{{$port}}\r{{end}}`, "Shows 24 ports"},
			{`{{for name:a,b,5-8}}`, "Lists, ranges and prefixes can be mixed: Gi1/0/1-4 Te1/1/1.", `{{for v:10,20,30-32}}vlan {{$v}}\r{{end}}`, "Creates VLANs 10, 20, 30, 31 and 32"},
			{`{{for name:{{?Label}}}}`, "Ask for the list.", `{{for port:{{?Ports|Gi1/0/1-4}}}}show interfaces {{$port}}\r{{end}}`, "Asks which ports to show"},
		}},
		{"Patterns", []HelpEntry{
			{`.  \d  \s  \S`, "Any character, a digit, a blank, anything but a blank.", "", ""},
			{`*  +  ?  {2,4}`, "Any number, at least one, at most one, two to four of what stands before.", "", ""},
			{`^  $  \b`, "Start of a line, end of a line, edge of a word.", "", ""},
			{`[abc]  (a|b)`, "One of these characters, or one of these words.", "", ""},
			{`\.  \?  \(`, "Put a backslash before a special character to mean the character itself.", "", ""},
			{`(?-i:Gi)`, "Capitals do not matter unless you write it like this.", "", ""},
		}},
	}
}
