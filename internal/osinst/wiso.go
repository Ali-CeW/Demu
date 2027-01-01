//go:build windows

package osinst

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"olfe.tr/demu/internal/fetch"
)

// ISOOptions describe cleaned installation images made from a Windows ISO.
type ISOOptions struct {
	ISO     string           `json:"iso"`
	Edition int              `json:"edition"`
	Levels  []Level          `json:"levels"`
	Names   map[Level]string `json:"names"` // level names for the file names, in the language of the user
	RDP     bool             `json:"rdp"`
	Dir     string           `json:"dir"`
}

// ISOFile is one of the files that are made.
type ISOFile struct {
	Path  string
	Label string
	Title string // what Windows Setup shows in its list
	Level Level
}

var releases = map[int]string{14393: "1607", 17763: "1809", 19041: "2004", 19042: "20H2", 19043: "21H1", 19044: "21H2", 19045: "22H2",
	22000: "21H2", 22621: "22H2", 22631: "23H2", 26100: "24H2", 26200: "25H2"}

// release is the version as Microsoft writes it. Windows 10 kept the build number
// 19041 in its images after 2004; only the update number tells them apart.
func (e *Edition) release() string {
	if e.Build == 19041 && e.Update >= 2130 {
		return "22H2"
	}
	if e.Build == 19041 && e.Update >= 1288 {
		return "21H2"
	}
	return releases[e.Build]
}

var (
	reWord = regexp.MustCompile(`^[A-Za-z]{2,14}$`) // what a boot menu can show
	reJunk = regexp.MustCompile(`[^A-Za-z0-9]+`)
)

// Files names the results, for example Windows_10_Pro_22H2_TR_Debloat_4_Max.iso.
// The number keeps the levels in order; images.js reads the name again.
func (o *ISOOptions) Files(e *Edition) ([]ISOFile, error) {
	levels := slices.Clone(o.Levels)
	slices.Sort(levels)
	levels = slices.Compact(levels)
	if len(levels) == 0 {
		return nil, errors.New("choose at least one clean-up level")
	}
	name := strings.Trim(reJunk.ReplaceAllString(e.Name, "_"), "_")
	if r := e.release(); r != "" && !e.Server {
		name += "_" + r
	}
	lang, _, _ := strings.Cut(e.Lang, "-")
	if lang != "" {
		name += "_" + strings.ToUpper(lang)
	}
	var out []ISOFile
	for _, l := range levels {
		if !l.valid() {
			return nil, errors.New("this clean-up level does not exist")
		}
		word := o.Names[l]
		if !reWord.MatchString(word) {
			word = levelNames[l]
		}
		title := strings.TrimSpace(e.Name)
		if r := e.release(); r != "" && !e.Server {
			title += " " + r
		}
		if title += " - Demu"; l > 0 {
			title += " Debloat " + word
		}
		label := strings.ToUpper(strings.ReplaceAll(name, "Windows", "W") + "_" + word)
		file := name + "_Normal.iso"
		if l > 0 {
			file = fmt.Sprintf("%s_Debloat_%d_%s.iso", name, l, word)
		}
		out = append(out, ISOFile{Path: filepath.Join(o.Dir, file), Label: label[:min(len(label), 32)], Title: title, Level: l})
	}
	return out, nil
}

// answer is the answer file of the ISO. Nothing in it erases a disk: Setup asks
// for the disk, and later for the name and password of the user.
func (o *ISOOptions) answer(e *Edition) string {
	comp := func(name, body string) string {
		return `<component name="` + name + `" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">` + body + `</component>`
	}
	run := ""
	if !e.Server && e.Build >= 22000 {
		for i, v := range []string{"BypassTPMCheck", "BypassSecureBootCheck", "BypassRAMCheck"} {
			run += fmt.Sprintf(`<RunSynchronousCommand wcm:action="add"><Order>%d</Order><Path>reg.exe add HKLM\SYSTEM\Setup\LabConfig /v %s /t REG_DWORD /d 1 /f</Path></RunSynchronousCommand>`, i+1, v)
		}
		run = "<RunSynchronous>" + run + "</RunSynchronous>"
	}
	key := ""
	if !e.Server && !strings.Contains(e.Edition, "Eval") {
		key = "<ProductKey><Key></Key><WillShowUI>Never</WillShowUI></ProductKey>"
	}
	remote := ""
	if o.RDP {
		remote = `<settings pass="specialize">` + remoteDesktop(comp) + "</settings>\n"
	}
	return `<?xml version="1.0" encoding="utf-8"?>
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State">
<settings pass="windowsPE">` + comp("Microsoft-Windows-Setup", run+"<UserData>"+key+"<AcceptEula>true</AcceptEula></UserData>") + `</settings>
` + remote + `<settings pass="oobeSystem">` + comp("Microsoft-Windows-Shell-Setup", "<OOBE><HideEULAPage>true</HideEULAPage><HideOnlineAccountScreens>true</HideOnlineAccountScreens><HideWirelessSetupInOOBE>true</HideWirelessSetupInOOBE><ProtectYourPC>3</ProtectYourPC></OOBE>"+firstLogon) + `</settings>
</unattend>
`
}

// CleanISO makes the images. It reads every file back from the drive before the
// file gets its final name.
func CleanISO(ctx context.Context, o *ISOOptions, e *Edition, workDir string, attach func(*os.Process), phase func(string), percent func(float64), info, warn func(string)) ([]ISOFile, error) {
	files, err := o.Files(e)
	if err != nil {
		return nil, err
	}
	var sets []map[string]any
	for _, f := range files {
		sets = append(sets, map[string]any{"level": f.Level, "out": f.Path + ".part", "label": f.Label, "title": f.Title, "text": f.Title})
		defer os.Remove(f.Path + ".part")
	}
	var made []struct{ Path, SHA256 string }
	var jerr error
	rdp := &Options{RDP: o.RDP}
	err = runScript(ctx, workDir, map[string]any{"mode": "iso", "iso": o.ISO, "edition": e.Index, "name": e.Name, "flags": e.Edition, "client": !e.Server && !strings.Contains(e.Edition, "Eval"), "rdp": o.RDP,
		"sets": sets, "unattend": o.answer(e), "first": rdp.first()}, attach, func(k byte, t string) {
		switch k {
		case 'A':
			phase(t)
		case 'P':
			if v, err := strconv.ParseFloat(t, 64); err == nil {
				percent(v)
			}
		case 'I':
			info(t)
		case 'U':
			warn(t)
		case 'J':
			var m struct{ Path, SHA256 string }
			jerr = errors.Join(jerr, json.Unmarshal([]byte(t), &m))
			made = append(made, m)
		}
	})
	if err = errors.Join(err, jerr); err != nil {
		return nil, err
	}
	if len(made) != len(files) {
		return nil, errors.New("the ISO files are incomplete")
	}
	for i, m := range made {
		phase("Checking the ISO file")
		sum, err := fetch.Sum(ctx, files[i].Path+".part", func(done, total int64) { percent(float64(done) * 100 / float64(total)) })
		if err != nil {
			return nil, err
		}
		if sum != m.SHA256 {
			return nil, fetch.ErrDrive
		}
	}
	for _, f := range files {
		if err := os.Rename(f.Path+".part", f.Path); err != nil {
			return nil, err
		}
	}
	return files, nil
}
