package sharemount

import "strings"

// Explain puts a plain next step in front of a raw mount error; the cause is
// kept, so it must already be free of secrets.
func Explain(protocol, host, cause string) string {
	hint := hintFor(protocol, host, strings.ToLower(cause))
	if hint == "" {
		return cause
	}
	return hint + " (" + cause + ")"
}

func hintFor(protocol, host, cause string) string {
	smb := protocol == "cifs"
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(cause, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("not reachable", "connection refused", "timed out", "deadline exceeded", "no route to host"):
		if smb {
			return "The NAS does not answer: check that SMB is turned on and the firewall allows this server"
		}
		return "The NAS does not answer: check that NFS is turned on and the firewall allows this server"
	case strings.HasSuffix(strings.ToLower(host), ".local") && has("resolv", "no such host", "invalid argument", "no such device or address"):
		return "Docker cannot resolve .local names: use the NAS's IP address as the host"
	case has("permission denied", "operation not permitted", "access denied"):
		if smb {
			return "The NAS refused the sign in: check the user name, the password and the user's access to this shared folder"
		}
		return "The NAS refused this server: add an NFS permission rule for its IP address on the shared folder"
	case has("no such file or directory"):
		if smb {
			return "No shared folder by that name: an SMB path is the share name, for example /media, without the volume"
		}
		return "No export at that path: use the mount path the NAS shows, for example /volume1/media"
	case has("protocol not supported"):
		return "The NAS does not offer this protocol version: turn on NFSv4.1, or set the mount options to nfsvers=3,nolock"
	}
	return ""
}
