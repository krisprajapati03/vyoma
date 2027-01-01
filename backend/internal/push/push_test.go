package push

import (
	"crypto/ecdh"
	"testing"
)

// The worked example of RFC 8291, section 5: same keys and salt must give exactly the same bytes.
func TestEncryptMatchesRFC8291(t *testing.T) {
	must := func(s string) []byte {
		b, err := decode(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	eph, err := ecdh.P256().NewPrivateKey(must("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt([]byte("When I grow up, I want to be a watermelon"),
		must("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
		must("BTBZMqHH6r4Tts7J_aSIgg"), eph, must("DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatalf("got  %s\nwant %s", b64.EncodeToString(got), want)
	}
}

func TestOnlyRealPushServicesAreCalled(t *testing.T) {
	for u, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc": true,
		"https://web.push.apple.com/abc":                         true,
		"https://wns2-pn1p.notify.windows.com/w/?token=abc":      true,
		"http://fcm.googleapis.com/x":                            false,
		"https://localhost/x":                                    false,
		"https://169.254.169.254/latest":                         false,
		"https://fcm.googleapis.com.evil.example/x":              false,
		"https://evilnotify.windows.com.example/x":               false,
		"https://fcm.googleapis.com:8443/x":                      false,
		"https://a@fcm.googleapis.com/x":                         false,
	} {
		if allowedEndpoint(u) != want {
			t.Errorf("%s: want %v", u, want)
		}
	}
}
