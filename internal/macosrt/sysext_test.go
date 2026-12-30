package macosrt

import "testing"

func TestParseSystemExtensions(t *testing.T) {
	out := "3 extension(s)\n" +
		"--- com.apple.system_extension.network_extension (Go to System Settings)\n" +
		"enabled\tactive\tteamID\tbundleID (version)\tname\t[state]\n" +
		"*\t*\tAAA\tcom.acme.filter (1.0/1)\tAcme Filter\t[activated enabled]\n" +
		"\t\tBBB\tcom.old.filter (1.0/1)\tOld\t[terminated waiting to uninstall on reboot]\n" +
		"--- com.apple.system_extension.endpoint_security\n" +
		"*\t\tCCC\tcom.edr.agent (2/2)\tEDR\t[activated waiting for user]\n" +
		"--- com.apple.system_extension.driver_extension\n" +
		"*\t*\tDDD\tcom.usb.driver (1/1)\tUSB\t[activated enabled]\n"
	got := ParseSystemExtensions(out)
	if len(got) != 2 || got[0].BundleID != "com.acme.filter" || got[0].Waiting || !got[1].Waiting || got[1].Kind != "endpoint security" {
		t.Fatalf("%+v", got)
	}
	if ParseSystemExtensions("0 extension(s)\n") != nil {
		t.Fatal("expected none")
	}
}
