package winnet_test

import (
	"testing"

	"netsplit/internal/winnet"
)

func TestParseAdbDevices(t *testing.T) {
	sample := "* daemon not running; starting now at tcp:5037\n" +
		"* daemon started successfully\n" +
		"List of devices attached\n" +
		"PHONE0001\tdevice\n" +
		"ABCD1234\tunauthorized\n" +
		"OFFLINE99\toffline\n\n"

	online, unauth := winnet.ParseAdbDevices(sample)
	if len(online) != 1 || online[0] != "PHONE0001" {
		t.Fatalf("unexpected online devices: %+v", online)
	}
	if unauth != 1 {
		t.Fatalf("expected unauthorized=1, got %d", unauth)
	}
}

func TestHasAdbForward(t *testing.T) {
	list := "PHONE0001 tcp:7890 tcp:7890\n" +
		"OTHERDEV tcp:1080 tcp:1081\n"

	if !winnet.HasAdbForward(list, "PHONE0001", 7890, 7890) {
		t.Fatal("expected match for PHONE0001 7890->7890")
	}
	if winnet.HasAdbForward(list, "PHONE0001", 7890, 7891) {
		t.Fatal("did not expect match for mismatched remote port")
	}
	if winnet.HasAdbForward(list, "OTHERDEV", 7890, 7890) {
		t.Fatal("did not expect match for different device")
	}
	if !winnet.HasAdbForward(list, "", 1080, 1081) {
		t.Fatal("expected wildcard device match for 1080->1081")
	}
}
