package i18n

import "testing"

func TestParseAndT(t *testing.T) {
	cases := []struct {
		raw  string
		want Lang
	}{
		{"", Ko},
		{"ko", Ko},
		{"ko_KR.UTF-8", Ko},
		{"en", En},
		{"EN", En},
		{"en_US.UTF-8", En},
		{"en-GB", En},
		{"ja_JP", Ko},
	}
	for _, tc := range cases {
		if got := Parse(tc.raw); got != tc.want {
			t.Errorf("Parse(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	t.Setenv(EnvVar, "")
	if IsEnglish() || T("한글", "English") != "한글" {
		t.Fatalf("default locale should be Ko")
	}
	t.Setenv(EnvVar, "en_US.UTF-8")
	if !IsEnglish() || T("한글", "English") != "English" {
		t.Fatalf("en_US.UTF-8 locale should be En")
	}
}
