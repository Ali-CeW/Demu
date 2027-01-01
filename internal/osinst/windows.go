package osinst

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"

	"olfe.tr/demu/internal/osinst/region"
)

//go:embed windows.ps1
var winScript string

//go:embed first.ps1
var firstScript string

// Edition is a Windows edition inside the ISO.
type Edition struct {
	Index   int    `json:"index"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Build   int    `json:"build"`
	Update  int    `json:"update"`
	Arch    int    `json:"arch"`
	Server  bool   `json:"server"`
	Core    bool   `json:"core"`
	Edition string `json:"edition"`
	Lang    string `json:"lang"`
}

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// secret is the password format of the answer file: base64(UTF-16LE(password + field name)).
func secret(p, field string) string {
	u := utf16.Encode([]rune(p + field))
	b := make([]byte, 0, len(u)*2)
	for _, x := range u {
		b = binary.LittleEndian.AppendUint16(b, x)
	}
	return base64.StdEncoding.EncodeToString(b)
}

const firstLogon = `<FirstLogonCommands><SynchronousCommand wcm:action="add"><Order>1</Order><CommandLine>powershell.exe -NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File C:\Windows\Setup\Scripts\demu-first.ps1</CommandLine></SynchronousCommand></FirstLogonCommands>`

func remoteDesktop(comp func(name, body string) string) string {
	return comp("Microsoft-Windows-TerminalServices-LocalSessionManager", "<fDenyTSConnections>false</fDenyTSConnections>") +
		comp("Networking-MPSSVC-Svc", `<FirewallGroups><FirewallGroup wcm:action="add" wcm:keyValue="RemoteDesktop"><Active>true</Active><Group>@FirewallAPI.dll,-28752</Group><Profile>all</Profile></FirewallGroup></FirewallGroups>`)
}

func (o *Options) unattend(e *Edition) string {
	comp := func(name, body string) string {
		return `<component name="` + name + `" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">` + body + `</component>`
	}
	key := ""
	if o.Key != "" {
		key = "<ProductKey>" + o.Key + "</ProductKey>"
	}
	tz := "<TimeZone>" + region.WindowsZone(o.Timezone) + "</TimeZone>"
	pw := func(tag, field string) string {
		return "<" + tag + "><Value>" + secret(o.Password, field) + "</Value><PlainText>false</PlainText></" + tag + ">"
	}
	acc := ""
	if e.Server {
		acc = pw("AdministratorPassword", "AdministratorPassword")
	}
	if !e.Server || !strings.EqualFold(o.User, "Administrator") {
		acc += `<LocalAccounts><LocalAccount wcm:action="add">` + pw("Password", "Password") + `<Name>` + esc(o.User) + `</Name><DisplayName>` + esc(o.User) + `</DisplayName><Group>Administrators</Group></LocalAccount></LocalAccounts>`
	}
	// Set here as well as in first.ps1, because Windows skips SetupComplete.cmd
	// with an OEM product key.
	remote := ""
	if o.RDP {
		remote = remoteDesktop(comp)
	}
	return `<?xml version="1.0" encoding="utf-8"?>
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State">
<settings pass="specialize">` +
		comp("Microsoft-Windows-Shell-Setup", "<ComputerName>"+esc(o.Hostname)+"</ComputerName>"+key+tz) + remote + `
</settings>
<settings pass="oobeSystem">` +
		comp("Microsoft-Windows-International-Core", "<InputLocale>"+o.kb().Input()+"</InputLocale><SystemLocale>"+o.loc().System()+"</SystemLocale><UILanguage>"+esc(e.Lang)+"</UILanguage><UserLocale>"+o.loc().Windows+"</UserLocale>") +
		comp("Microsoft-Windows-Shell-Setup", "<OOBE><HideEULAPage>true</HideEULAPage><HideLocalAccountScreen>true</HideLocalAccountScreen><HideOnlineAccountScreens>true</HideOnlineAccountScreens><HideWirelessSetupInOOBE>true</HideWirelessSetupInOOBE><ProtectYourPC>3</ProtectYourPC></OOBE><UserAccounts>"+acc+"</UserAccounts>"+tz+
			firstLogon) + `
</settings>
</unattend>
`
}

func (o *Options) first() string {
	rdp := "0"
	if o.RDP {
		rdp = "1"
	}
	return strings.NewReplacer("@CIDR@", o.CIDR, "@GW@", o.Gateway, "@DNS@", o.DNS, "'@RDP@'", "'"+rdp+"'").Replace(firstScript)
}

func runScript(ctx context.Context, workDir string, cfg map[string]any, attach func(*os.Process), line func(kind byte, text string)) error {
	dir, err := os.MkdirTemp(workDir, "win-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) // this removes the password
	cfg["scratch"] = dir
	j, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	ps, cf := filepath.Join(dir, "install.ps1"), filepath.Join(dir, "install.json")
	if err := os.WriteFile(ps, append([]byte("\xef\xbb\xbf"), winScript...), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(cf, j, 0o600); err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", ps, "-Config", cf)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	iso := cfg["iso"].(string)
	openISO(iso)
	defer closeISO(iso)
	if err := cmd.Start(); err != nil {
		return err
	}
	attach(cmd.Process)
	stop := context.AfterFunc(ctx, func() {
		// DISM is a child process; stop the whole tree.
		k := exec.Command(filepath.Join(os.Getenv("SystemRoot"), `System32\taskkill.exe`), "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		k.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		_ = k.Run()
	})
	defer stop()
	fail := ""
	s := bufio.NewScanner(out)
	s.Buffer(nil, 4<<20)
	for s.Scan() {
		if t := s.Text(); len(t) > 2 && t[1] == ' ' {
			switch t[0] {
			case 'E':
				fail = t[2:]
			case 'M':
				isoMounted(iso)
			default:
				line(t[0], t[2:])
			}
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		release(cmd.Process.Pid, filepath.Join(dir, "work.vhdx"))
		return ctx.Err()
	}
	if fail != "" {
		return errors.New(fail)
	}
	if err != nil {
		return fmt.Errorf("the Windows installation script stopped: %w", err)
	}
	return nil
}

// Several installations can use one ISO at the same time. The last one closes it, if the program opened it.
var (
	isoMu   sync.Mutex
	isoUsed = map[string]int{}
	isoOurs = map[string]bool{}
)

func openISO(p string) {
	isoMu.Lock()
	defer isoMu.Unlock()
	isoUsed[strings.ToLower(p)]++
}

func isoMounted(p string) {
	isoMu.Lock()
	defer isoMu.Unlock()
	isoOurs[strings.ToLower(p)] = true
}

func closeISO(p string) {
	isoMu.Lock()
	defer isoMu.Unlock()
	k := strings.ToLower(p)
	if isoUsed[k]--; isoUsed[k] > 0 {
		return
	}
	delete(isoUsed, k)
	if isoOurs[k] {
		delete(isoOurs, k)
		dismount(p)
	}
}

var dismount = func(image string) {
	cleanup("Dismount-DiskImage -ImagePath $env:OLFE_IMAGE -ErrorAction SilentlyContinue | Out-Null", "OLFE_IMAGE="+image)
}

// release detaches the virtual disk and the registry hives left behind by a script that was killed.
func release(pid int, vhd string) {
	cleanup("'SW','SY','DU' | ForEach-Object { reg.exe unload \"HKLM\\OLFE_${_}_$env:OLFE_PID\" 2>$null }; if (Test-Path $env:OLFE_IMAGE) { Dismount-DiskImage -ImagePath $env:OLFE_IMAGE -ErrorAction SilentlyContinue | Out-Null }",
		"OLFE_PID="+strconv.Itoa(pid), "OLFE_IMAGE="+vhd)
}

// Detach lets go of virtual disks in the work folder of a program that was ended by force,
// so that the folder can be deleted.
func Detach(workDir string) {
	l, _ := filepath.Glob(filepath.Join(workDir, "win-*", "work.vhdx"))
	for _, v := range l {
		dismount(v)
	}
}

func cleanup(script string, env ...string) {
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", script)
	c.Env = append(os.Environ(), env...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	_ = c.Run()
}

// Editions lists the editions of a Windows ISO.
func Editions(ctx context.Context, iso, workDir string) ([]Edition, error) {
	var l []Edition
	var jerr error
	err := runScript(ctx, workDir, map[string]any{"mode": "list", "iso": iso}, func(*os.Process) {}, func(k byte, t string) {
		if k == 'J' {
			jerr = json.Unmarshal([]byte(t), &l)
		}
	})
	if err = errors.Join(err, jerr); err != nil {
		return nil, err
	}
	out := l[:0]
	for _, e := range l {
		if e.Arch == 9 && e.Build >= 14393 { // x64, Windows 10 1607 / Server 2016 and later
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("this ISO has no supported 64-bit Windows (10, 11, Server 2016 and later)")
	}
	return out, nil
}

// InstallWindows applies the image to the disk and writes the first start settings.
func InstallWindows(ctx context.Context, iso, workDir string, disk int, size int64, o *Options, e *Edition, attach func(*os.Process), phase func(string), percent func(float64), info, warn func(string)) error {
	return runScript(ctx, workDir, map[string]any{"mode": "install", "iso": iso, "disk": disk, "size": size, "edition": e.Index, "bios": o.BIOS,
		"level": o.Clean, "timezone": region.WindowsZone(o.Timezone), "unattend": o.unattend(e), "first": o.first()}, attach, func(k byte, t string) {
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
		}
	})
}
