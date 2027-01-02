package adopt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

const mediaCompose = `x-common: &common
  restart: unless-stopped
services:
  web:
    <<: *common
    image: nginx:${TAG}
    env_file: web.env
    ports: ["8080:80"]
    volumes:
      - data:/data
      - ./media:/media
  worker:
    image: alpine:3.20
    volumes: [data:/data]
volumes:
  data:
`

func TestScanFolderPreviewsDataAndHidesValues(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "my_stack", "compose.yaml"), mediaCompose)
	writeFile(t, filepath.Join(root, "my_stack", ".env"), "TAG=1.27\n")
	writeFile(t, filepath.Join(root, "my_stack", "web.env"), "API_TOKEN=hunter2hunter2\n")

	scan, err := ScanFolder(root, FolderLimitsFromEnv())
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Projects) != 1 {
		t.Fatalf("projects: %+v", scan.Projects)
	}
	p := scan.Projects[0]
	if len(p.Blockers) != 0 || p.AppName != "my-stack" {
		t.Fatalf("app %q blockers %+v", p.AppName, p.Blockers)
	}
	var copied, reused []FolderVolume
	for _, v := range p.Volumes {
		if v.Kind == VolumeCopy {
			copied = append(copied, v)
		} else {
			reused = append(reused, v)
		}
	}
	if len(copied) != 1 || copied[0].Source != "my_stack_data" || copied[0].Dest != "app-my-stack-web-data" {
		t.Fatalf("copies: %+v", copied)
	}
	if len(reused) != 1 || !strings.HasSuffix(reused[0].Source, "/my_stack/media") {
		t.Fatalf("binds: %+v", reused)
	}
	out, err := json.Marshal(scan)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "hunter2") {
		t.Fatal("an env value leaked into the scan")
	}

	prepared, err := PrepareFolderProject(root, p.Path, "", FolderLimitsFromEnv())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(prepared.Body), "hunter2") {
		t.Fatal("an env value was written into the compose body")
	}
	if prepared.InterpEnv["API_TOKEN"] != "hunter2hunter2" {
		t.Fatal("env_file value is not supplied for interpolation")
	}
}

func TestScanFolderRefusals(t *testing.T) {
	if _, err := ScanFolder("/etc", FolderLimitsFromEnv()); err == nil {
		t.Fatal("system path was scanned")
	}
	link := filepath.Join(t.TempDir(), "etc")
	if err := os.Symlink("/usr/bin", link); err != nil {
		t.Fatal(err)
	}
	if _, err := ScanFolder(link, FolderLimitsFromEnv()); err == nil {
		t.Fatal("symlink to a system path was scanned")
	}

	root, outside := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(outside, "compose.yaml"), "services:\n  a:\n    image: alpine:3.20\n")
	writeFile(t, filepath.Join(root, "linked", "keep"), "")
	if err := os.Symlink(filepath.Join(outside, "compose.yaml"), filepath.Join(root, "linked", "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "sys", "compose.yaml"), "services:\n  a:\n    image: alpine:3.20\n    volumes: [\"/etc:/host\"]\n")
	writeFile(t, filepath.Join(root, "a", "b", "c", "d", "compose.yaml"), "services: {}\n")

	scan, err := ScanFolder(root, FolderLimitsFromEnv())
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Projects) != 2 {
		t.Fatalf("want linked and sys only, got %+v", scan.Projects)
	}
	for _, p := range scan.Projects {
		if len(p.Blockers) == 0 {
			t.Fatalf("%s should be blocked", p.Name)
		}
	}
}

func TestFolderRefusesPlatformVolume(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "evil", "compose.yaml"), "services:\n  a:\n    image: alpine:3.20\n    volumes: [\"d:/d\"]\nvolumes:\n  d:\n    external: true\n    name: app-other-web-data\n")
	scan, err := ScanFolder(root, FolderLimitsFromEnv())
	if err != nil || len(scan.Projects) != 1 {
		t.Fatalf("scan: %v %+v", err, scan)
	}
	for _, n := range scan.Projects[0].Blockers {
		if n.Code == "platform_volume" {
			return
		}
	}
	t.Fatalf("another app's volume was accepted: %+v", scan.Projects[0].Blockers)
}

func TestOpenInsideRefusesSwappedPaths(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret"), "x")
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "file")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "dir")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(root, "file"), filepath.Join(root, "dir", "secret")} {
		if f, err := openInside(root, p); err == nil {
			_ = f.Close()
			t.Fatalf("%s was opened", p)
		}
	}
}

func TestFolderSkipsProfiledServices(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "shop", "compose.yaml"), "services:\n  web:\n    image: alpine:3.20\n  debug:\n    image: alpine:3.20\n    profiles: [dev]\n")
	scan, err := ScanFolder(root, FolderLimitsFromEnv())
	if err != nil || len(scan.Projects) != 1 {
		t.Fatalf("scan: %v %+v", err, scan)
	}
	p := scan.Projects[0]
	if len(p.Services) != 1 || p.Services[0].Name != "web" {
		t.Fatalf("services: %+v", p.Services)
	}
	for _, n := range p.Warnings {
		if n.Code == "profile_skipped" && n.Subject == "debug" {
			return
		}
	}
	t.Fatalf("skipped service not named: %+v", p.Warnings)
}
