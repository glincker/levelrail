package api

import (
	"strings"
	"testing"
)

func TestTemplateSafeArgvTable(t *testing.T) {
	const leak = "LEAKvalue77"
	redacted := [][]string{
		{"sh", "-c", `echo '{"password":"a\"b` + leak + `"}'`},
		{"sh", "-c", `echo "{\"password\":\"x` + leak + `\"}"`},
		{"mysql", "-p" + leak, "db"},
		{"mysql", "-p", leak, "db"},
		{"sh", "-c", "cd /x && mysqldump -p" + leak + " db"},
		{"sh", "-c", "FOO=1 mysql -p " + leak},
		{"sshpass", "-p", leak, "ssh", "host"},
		{"redis-cli", "-a", leak, "ping"},
		{"sh", "-c", "echo " + leak + " | docker login --password-stdin reg.example.com"},
		{"sh", "-c", "printf '%s' " + leak + " | podman login -u me --password-stdin"},
		{"app", "--url", "https://u:" + leak + "@x.test/a"},
		{"app", "--url", "https://x.test/a?sig=" + leak + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{"app", "--password='my " + leak + " word'"},
		{"app", "--password", "-" + leak},
		{"app", "-H", "X-Api-Key: " + leak},
		{"app", "-H", "Authorization: Token " + leak},
		{"sh", "-c", "curl -H 'X-Api-Key: " + leak + "' x"},
		{"sh", "-c", "curl -H 'Authorization: Token " + leak + "' x"},
		{"sh", "-c", "echo $(mysql -p" + leak + " db)"},
		{"sh", "-c", "echo `mysql -p" + leak + "`"},
		{"sh", "-c", "x=$(curl -H 'X-Api-Key: " + leak + "' u)"},
		{"curl", "https://admin:" + leak + "@x.test/?a=1&b=2"},
		{"sh", "-c", "exec mysql -p" + leak},
		{"sh", "-c", "if true; then mysql -p" + leak + "; fi"},
		{"env", "mysql", "-p" + leak},
		{"sudo", "-E", "mysql", "-p" + leak},
		{"app", "--password", "$uper" + leak},
		{"app", "--password", "$2y$10$" + leak},
		{"app", "--password=$(cat " + leak + ")"},
		{"app", "--data=sig:0123456789abcdef0123456789abcdef" + leak},
		{"sh", "-c", "app --opt=sig:0123456789abcdef0123456789abcdef" + leak},
		{"curl", "-u", "admin:" + leak},
		{"curl", "--user=admin:" + leak},
		{"curl", "--proxy-user", "p:" + leak},
		{"app", "-u", "admin:" + leak},
		{"sh", "-c", "echo `curl -u admin:" + leak + " x`"},
		{"sh", "-c", "curl -u admin:" + leak + " x"},
		{"sh", "-c", "(mysql -p" + leak + ")"},
		{"sh", "-c", "a && (env mysql -p" + leak + ")"},
		{"app", "--token", strings.Repeat("a1", 20)},
	}
	for _, in := range redacted {
		out := strings.Join(templateSafeArgv("web", "COMMAND", in), " ")
		if strings.Contains(out, leak) || !strings.Contains(out, "${SERVICE_SECRET_WEB_COMMAND_SECRET_") {
			t.Errorf("not redacted: %q -> %q", in, out)
		}
	}
	preserved := [][]string{
		{"sh", "-c", "mkdir -p /data"},
		{"cp", "-p", "src", "dst"},
		{"find", "/", "-print", "-perm", "644"},
		{"app", "--url", "https://x.test/?sort_key=name"},
		{"sh", "-c", "app --password=$(cat /run/s)"},
		{"sh", "-c", "app --password $PASS"},
		{"sh", "-c", "app --password=${PASS}"},
		{"curl", "https://x.test/?a=1&b=2"},
		{"app", "--image", "ghcr.io/acme/web@sha256:" + strings.Repeat("ab12", 16)},
		{"app", "--image=sha256:" + strings.Repeat("ab12", 16)},
		{"git", "checkout", strings.Repeat("ab12cd34ef", 4)},
		{"sh", "-c", "git checkout " + strings.Repeat("ab12cd34ef", 4)},
		{"docker", "run", "-u", "appuser:appgroup", "img"},
		{"app", "-u", "1000:1000"},
		{"app", "-u", "root"},
		{"app", "--password", "${SERVICE_SECRET_WEB_COMMAND_SECRET_1}"},
		{"sh", "-c", "app --password=$(cat /run/s) && echo $HOME | docker login --password-stdin"},
		{"sh", "-c", "echo $TOKEN | docker login --password-stdin"},
		{"mysql", "-p", "8080:80"},
		{"sh", "-c", "mkdir -p /a && mysql -h db"},
	}
	for _, in := range preserved {
		out := templateSafeArgv("web", "COMMAND", in)
		if strings.Join(out, "\x00") != strings.Join(in, "\x00") {
			t.Errorf("changed: %q -> %q", in, out)
		}
	}
}

func TestPlaceholderKeyPartUnique(t *testing.T) {
	seen := map[string]string{}
	for _, name := range []string{"my-db", "my_db", "my.db", "web"} {
		k := placeholderKeyPart(name)
		if prev, ok := seen[k]; ok {
			t.Errorf("%q and %q share %q", prev, name, k)
		}
		seen[k] = name
	}
	if placeholderKeyPart("web") != "WEB" {
		t.Error("plain names keep a plain key")
	}
}

func TestTemplateSafeArgvSecondSaveGetsNewKey(t *testing.T) {
	const leak = "Zq8vN3kLp2Xr9TbW"
	in := []string{"serve", "--token", "${SERVICE_SECRET_WEB_COMMAND_SECRET_1}", "--password", leak}
	out := strings.Join(templateSafeArgv("web", "COMMAND", in), " ")
	if strings.Contains(out, leak) || strings.Count(out, "WEB_COMMAND_SECRET_1}") != 1 || !strings.Contains(out, "WEB_COMMAND_SECRET_2}") {
		t.Fatalf("second literal reused a key: %s", out)
	}
	sh := []string{"sh", "-c", "run ${SERVICE_SECRET_WEB_COMMAND_SECRET_1} && mysql -p" + leak + " db"}
	out = strings.Join(templateSafeArgv("web", "COMMAND", sh), " ")
	if strings.Contains(out, leak) || strings.Contains(out, "WEB_COMMAND_SECRET_1}") {
		t.Fatalf("sh form reused a key: %s", out)
	}
}
