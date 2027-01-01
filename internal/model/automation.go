package model

// Kinds of connections to other tools.
const (
	ConnAnsible    = "ansible"
	ConnTerraform  = "terraform"
	ConnNetBox     = "netbox"
	ConnAWS        = "aws"
	ConnProxmox    = "proxmox"
	ConnKubernetes = "kubernetes"
	ConnVault      = "vault"
)

// Connection is another tool that the program works with. Its token lives in
// the vault. Without a URL Ansible, Terraform and AWS are used through their
// command line tools, and Kubernetes always is.
type Connection struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	URL      string `json:"url,omitempty"`
	Username string `json:"username,omitempty"` // empty = the secret is a token
	Method   string `json:"method,omitempty"`   // vault: ldap or userpass, when there is a user name

	Org       string `json:"org,omitempty"`       // terraform
	Namespace string `json:"namespace,omitempty"` // vault
	Regions   string `json:"regions,omitempty"`   // aws, separated by commas
	Profile   string `json:"profile,omitempty"`   // aws command line tool

	Dir       string `json:"dir,omitempty"`       // playbooks or configuration
	Inventory string `json:"inventory,omitempty"` // ansible, below Dir unless it is absolute
	Tool      string `json:"tool,omitempty"`      // program to run instead of the usual one
	On        string `json:"on,omitempty"`        // session whose computer runs the tool, empty = this one

	Config  string `json:"config,omitempty"`  // kubernetes: kubeconfig file
	Context string `json:"context,omitempty"` // kubernetes: cluster in that file

	RefreshMin int     `json:"refreshMin,omitempty"` // 0 = only by hand
	Fills      []Fill  `json:"fills,omitempty"`
	Logins     []Login `json:"logins,omitempty"` // vault
}

// Fill puts what a filter finds into a folder of sessions.
type Fill struct {
	Folder       string `json:"folder"`
	Filter       string `json:"filter"`
	Address      string `json:"address,omitempty"`  // empty = the usual one, public, private, console, name …
	Protocol     string `json:"protocol,omitempty"` // ssm = shell through the aws program
	Port         int    `json:"port,omitempty"`
	Username     string `json:"username,omitempty"`
	CredentialID string `json:"credentialId,omitempty"`
	RuleSet      string `json:"ruleSet,omitempty"`
	ButtonBar    string `json:"buttonBar,omitempty"`
	Production   bool   `json:"production,omitempty"`
	Criticality  int    `json:"criticality,omitempty"`
}

// Login tells which sessions sign in with something from the vault server.
type Login struct {
	Folder   string `json:"folder"` // with everything below it, empty = all sessions
	Kind     string `json:"kind"`   // password, certificate
	Path     string `json:"path"`   // secret/path, or ssh/sign/role
	Field    string `json:"field,omitempty"`
	Username string `json:"username,omitempty"` // empty = from the secret, or the one of the session
	KeepMin  int    `json:"keepMin,omitempty"`  // how long a password is remembered
	Valid    string `json:"valid,omitempty"`    // time to ask for in a certificate, like 8h
}

// Request is a call of any web API.
type Request struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Method   string   `json:"method"`
	URL      string   `json:"url"`
	Headers  []Header `json:"headers,omitempty"`
	Body     string   `json:"body,omitempty"`
	Auth     string   `json:"auth,omitempty"`     // "", bearer, basic, header
	AuthName string   `json:"authName,omitempty"` // user name or name of the header
	Confirm  bool     `json:"confirm,omitempty"`
}

type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// LocalAPI lets programs on this computer drive the application.
type LocalAPI struct {
	On    bool `json:"on"`
	Port  int  `json:"port,omitempty"`
	Open  bool `json:"open"`
	Read  bool `json:"read"`
	Send  bool `json:"send"`
	Files bool `json:"files"`

	Hash string `json:"hash,omitempty"` // SHA-256 of the token
}
