package registry

import "testing"

func TestIsValidRepositoryName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"library/ubuntu", true},
		{"my-repo", true},
		{"my.repo", true},
		{"a_b/c.d", true},
		{"nested/path/repo", true},
		{"", false},
		{"UPPERCASE", false},
		{"../escape", false},
		{"dot/../traverse", false},
		{"trailing/", false},
		{"/leading", false},
		{"double//slash", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isValidRepositoryName(c.name); got != c.want {
				t.Fatalf("isValidRepositoryName(%q) = %v, want %v", c.name, got, c.want)
			}
		})
	}
}

func TestIsValidTag(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"latest", true},
		{"v1.2.3", true},
		{"release-2025_09", true},
		{"1", true},
		{"A", true},
		{"_underscore_start", true},
		{"", false},
		{".dot-start", false},
		{"-dash-start", false},
		{"../traversal", false},
		{"contains/slash", false},
		{"has space", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isValidTag(c.name); got != c.want {
				t.Fatalf("isValidTag(%q) = %v, want %v", c.name, got, c.want)
			}
		})
	}
}

func TestIsValidDigest(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", true},
		{"sha256:0000000000000000000000000000000000000000000000000000000000000000", true},
		{"", false},
		{"sha256", false},
		{"sha256:", false},
		{"sha256:abcdef0123456789", false},            // too short
		{"sha256:E3B0C44298FC1C149AFBF4C8996FB92427AE41E4649B934CA495991B7852B855", false}, // uppercase hex rejected
		{"sha512:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", false},
		{"multihash+base58:QmFoo_bar=", false},
		{":abcdef", false},
		{"../sha256:abc", false},
		{"sha256:abc/def", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isValidDigest(c.name); got != c.want {
				t.Fatalf("isValidDigest(%q) = %v, want %v", c.name, got, c.want)
			}
		})
	}
}

func TestIsValidReference(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"latest", true},
		{"sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", true},
		{"v1.0.0", true},
		{"", false},
		{"../escape", false},
		{"has/slash", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isValidReference(c.name); got != c.want {
				t.Fatalf("isValidReference(%q) = %v, want %v", c.name, got, c.want)
			}
		})
	}
}

func TestSafeJoinUnderBase(t *testing.T) {
	cases := []struct {
		name    string
		base    string
		rel     string
		wantErr bool
	}{
		{"normal", "/data", "images/foo/bar", false},
		{"with dots that stay inside", "/data", "images/./foo", false},
		{"dotdot that stays inside", "/data", "images/foo/../bar", false},
		{"empty rel", "/data", "", false},
		{"escape via dotdot", "/data", "../etc/passwd", true},
		{"escape via deep dotdot", "/data", "images/../../etc", true},
		{"absolute rel is joined, stays inside", "/data", "/etc/passwd", false}, // Go filepath.Join concatenates; /data + /etc/passwd = /data/etc/passwd
		{"just dotdot", "/data", "..", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := safeJoinUnderBase(c.base, c.rel)
			if (err != nil) != c.wantErr {
				t.Fatalf("safeJoinUnderBase(%q, %q) err=%v, wantErr=%v", c.base, c.rel, err, c.wantErr)
			}
		})
	}
}

func TestValidatorsRejectTraversal(t *testing.T) {
	traversals := []string{
		"..",
		"../",
		"../..",
		"../etc/passwd",
		"foo/../bar",
		"foo/..",
		".",
		"./foo",
	}
	for _, p := range traversals {
		t.Run(p, func(t *testing.T) {
			if isValidRepositoryName(p) {
				t.Errorf("isValidRepositoryName accepted traversal %q", p)
			}
			if isValidTag(p) {
				t.Errorf("isValidTag accepted traversal %q", p)
			}
			if isValidDigest(p) {
				t.Errorf("isValidDigest accepted traversal %q", p)
			}
			if isValidReference(p) {
				t.Errorf("isValidReference accepted traversal %q", p)
			}
		})
	}
}
