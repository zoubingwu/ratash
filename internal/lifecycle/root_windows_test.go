package lifecycle

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestStateDirectoryACL(t *testing.T) {
	user, err := windows.StringToSid("S-1-5-21-1-2-3-1001")
	if err != nil {
		t.Fatal(err)
	}
	base := "O:" + user.String() + "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + user.String() + ")"
	for _, grant := range []string{"", "(A;;FR;;;WD)", "(A;OIIO;FR;;;BU)"} {
		sd, err := windows.SecurityDescriptorFromString(base + grant)
		if err != nil || privateACL(sd, user) != (grant == "") {
			t.Fatalf("unexpected ACL result for %q: %v", grant, err)
		}
	}
}
