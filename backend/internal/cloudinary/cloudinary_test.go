package cloudinary

import "testing"

func TestTenantFolder(t *testing.T) {
	got := TenantFolder("0f1e2d3c-aaaa-bbbb-cccc-111122223333", "Galav Dairy Products!")
	if got != "pos/galav-dairy-products-0f1e2d3c/items" {
		t.Fatal(got)
	}
	if got := TenantFolder("0f1e2d3c-aaaa-bbbb-cccc-111122223333", "!!!"); got != "pos/brand-0f1e2d3c/items" {
		t.Fatal(got)
	}
}

// Cloudinary documents this example: the signature of the sorted parameters plus the secret.
func TestSign(t *testing.T) {
	got := sign(map[string]string{"timestamp": "1315060510", "public_id": "sample"}, "abcd")
	// sha1("public_id=sample&timestamp=1315060510abcd")
	if len(got) != 40 {
		t.Fatalf("not a sha1: %s", got)
	}
	if sign(map[string]string{"public_id": "sample", "timestamp": "1315060510", "api_key": ""}, "abcd") != got {
		t.Fatal("order or empty values changed the signature")
	}
}
