package niimbot

import (
	"regexp"
	"slices"
	"strings"
)

// model holds what the printer itself does not tell. Sideways printers feed
// the label along its long side, so the picture has to be turned.
type model struct {
	name             string
	ids              []int
	dpi              int
	sideways         bool
	minDens, maxDens int
	head             int // print head width in pixels, 0 = unknown
}

var models = []model{
	{"A20", []int{2817}, 203, false, 1, 5, 0},
	{"A203", []int{2818}, 203, false, 1, 5, 0},
	{"A63", []int{2054}, 300, false, 1, 15, 0},
	{"A8 P", []int{273}, 203, false, 1, 5, 0},
	{"B1", []int{4096}, 203, false, 1, 5, 384},
	{"B1 Pro", []int{4097}, 300, false, 1, 5, 0},
	{"B1 SE", []int{4098}, 203, false, 1, 5, 384},
	{"B11", []int{51457}, 203, false, 6, 15, 0},
	{"B16", []int{1792}, 203, true, 1, 3, 0},
	{"B18", []int{3584}, 203, true, 1, 3, 0},
	{"B18S", []int{3585}, 203, true, 1, 3, 0},
	{"B2", []int{6913}, 203, false, 1, 5, 0},
	{"B2 Pro", []int{6912}, 300, false, 1, 5, 0},
	{"B203", []int{2816}, 203, false, 1, 5, 0},
	{"B21", []int{768}, 203, false, 1, 5, 384},
	{"B21 Pro", []int{785}, 300, false, 1, 5, 576},
	{"B21 C2B", []int{771, 775}, 203, false, 1, 5, 384},
	{"B21 L2B", []int{769}, 203, false, 1, 5, 384},
	{"B21S", []int{777}, 203, false, 1, 5, 384},
	{"B21S C2B", []int{776}, 203, false, 1, 5, 384},
	{"B3", []int{52993}, 203, false, 1, 5, 0},
	{"B31", []int{5632}, 203, false, 1, 5, 0},
	{"B32", []int{2049}, 300, false, 1, 15, 0},
	{"B32R", []int{2050}, 300, false, 1, 15, 0},
	{"B3S", []int{256, 260, 262}, 203, false, 1, 5, 0},
	{"B3S A", []int{275}, 203, false, 1, 5, 0},
	{"B3S P", []int{272}, 203, false, 1, 5, 0},
	{"B4", []int{6656}, 203, false, 1, 5, 0},
	{"B4 Pro", []int{6657}, 300, false, 1, 5, 0},
	{"B50", []int{51713}, 203, false, 6, 15, 0},
	{"B50W", []int{51714}, 203, false, 6, 15, 0},
	{"C1", []int{5120}, 300, true, 1, 5, 0},
	{"D101", []int{2560}, 203, true, 1, 3, 0},
	{"Betty", []int{2561}, 203, true, 1, 3, 0},
	{"D11", []int{512}, 203, true, 1, 3, 96},
	{"D11 H", []int{528}, 300, true, 1, 5, 0},
	{"D11 Pro", []int{531}, 300, true, 1, 5, 0},
	{"D11S", []int{514}, 203, true, 1, 3, 96},
	{"D110", []int{2304, 2305}, 203, true, 1, 3, 96},
	{"D110 M", []int{2320}, 203, true, 1, 5, 96},
	{"EP2M H", []int{4610}, 300, false, 1, 5, 0},
	{"EP3M", []int{6402}, 300, false, 1, 5, 0},
	{"Fust", []int{513}, 203, true, 1, 5, 96},
	{"H1", []int{3840}, 203, true, 1, 3, 0},
	{"H1S", []int{4352}, 203, true, 1, 3, 0},
	{"K2", []int{6144}, 203, false, 1, 5, 0},
	{"K3", []int{4864}, 203, false, 1, 5, 0},
	{"K3 W", []int{4865}, 203, false, 1, 5, 0},
	{"K4", []int{7168}, 203, false, 1, 15, 0},
	{"M2 H", []int{4608}, 300, false, 1, 5, 0},
	{"M3", []int{6400}, 300, false, 1, 5, 0},
	{"N1", []int{3586}, 203, true, 1, 3, 0},
	{"S6", []int{257, 258, 259, 261}, 203, false, 1, 5, 0},
	{"S6 P", []int{274}, 203, false, 1, 5, 0},
	{"T8S", []int{2053}, 300, false, 1, 15, 0},
	{"TP2M H", []int{4609}, 300, false, 1, 5, 0},
	{"Z401", []int{2051}, 300, false, 1, 15, 0},
}

func modelByID(id int) (model, bool) {
	for _, m := range models {
		if slices.Contains(m.ids, id) {
			return m, true
		}
	}
	return model{}, false
}

// Advertised names look like "B21_Pro-H123456789" or "D110-G123456789".
var deviceName = regexp.MustCompile(`^(.+?)[-_ ]([A-Z0-9]*[0-9][A-Z0-9]*)$`)

// modelFromName guesses the model from a Bluetooth name, "" when it does not
// look like a printer of this brand.
func modelFromName(name string) string {
	s := strings.ToUpper(strings.TrimSpace(name))
	branded := strings.HasPrefix(s, "NIIMBOT")
	s = strings.TrimLeft(strings.TrimPrefix(s, "NIIMBOT"), "-_ ")
	lookup := func(s string) string {
		s = strings.NewReplacer("_", " ", "-", " ").Replace(s)
		for _, m := range models {
			if strings.ToUpper(m.name) == s {
				return m.name
			}
		}
		return ""
	}
	if g := deviceName.FindStringSubmatch(s); g != nil && (len(g[2]) >= 4 || branded) {
		if m := lookup(g[1]); m != "" {
			return m
		}
	}
	if branded {
		if m := lookup(s); m != "" {
			return m
		}
		return "NIIMBOT"
	}
	return ""
}

// Print sequences. Each printer family wants its own.
type taskKind int

const (
	taskV4    taskKind = iota // B21 Pro, D11 H and everything with protocol 4 or newer
	taskB1                    // B1, D101, B21 C2B
	taskD110                  // D110, B21S, newer D11
	taskB21                   // B21, B3S, B18 and other old printers
	taskB21L2                 // B21 L2B
	taskD11                   // first D11
	taskH1S                   // H1S
)

func pickTask(modelID, protocol int) taskKind {
	switch modelID {
	case 512: // D11
		if protocol == 1 || protocol == 2 {
			return taskD110
		}
		return taskD11
	case 514:
		return taskD11
	case 768:
		return taskB21
	case 769:
		return taskB21L2
	case 776, 777, 2304, 2305:
		return taskD110
	case 2320: // D110 M
		if protocol >= 4 {
			return taskV4
		}
		return taskB1
	case 4096, 771, 775, 4608, 3586, 2560:
		return taskB1
	case 528, 785, 4097, 5120, 5121:
		return taskV4
	case 4352:
		return taskH1S
	}
	switch {
	case protocol >= 4:
		return taskV4
	case protocol == 3:
		return taskB1
	}
	return taskB21
}
