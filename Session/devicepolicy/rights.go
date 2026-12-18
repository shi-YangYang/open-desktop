// Package devicepolicy defines the common ceiling on an enrolled session.
// Local opt-in and OS permissions are always required, even for a true flag.
package devicepolicy

type Rights struct {
	Enabled    bool `json:"enabled"`
	Control    bool `json:"control"`
	Clipboard  bool `json:"clipboard"`
	Files      bool `json:"files"`
	Sound      bool `json:"sound"`
	Unattended bool `json:"unattended"`
}

func Default() Rights {
	return Rights{Enabled: true, Control: true, Clipboard: true, Files: true, Sound: true, Unattended: true}
}

func (r Rights) Allows(feature string) bool {
	if !r.Enabled {
		return false
	}
	switch feature {
	case "control":
		return r.Control
	case "clipboard":
		return r.Clipboard
	case "files":
		return r.Files
	case "sound":
		return r.Sound
	case "unattended":
		return r.Unattended
	}
	return false
}
