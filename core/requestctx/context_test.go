package requestctx

import (
	"context"
	"testing"
)

func TestWithFrom(t *testing.T) {
	if got := From(context.Background()); got != (Values{}) {
		t.Fatalf("empty ctx: got %+v", got)
	}
	v := Values{RequestID: "r1", UserID: "u1", Language: "id"}
	if got := From(With(context.Background(), v)); got != v {
		t.Fatalf("got %+v, want %+v", got, v)
	}
}

func TestLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"":                        "",
		"*":                       "",
		"en":                      "en",
		"id-ID,id;q=0.9,en;q=0.8": "id-ID",
		" en-US ; q=0.7 , id":     "en-US",
		"fr;q=0.5":                "fr",
	} {
		if got := Language(in); got != want {
			t.Errorf("Language(%q) = %q, want %q", in, got, want)
		}
	}
}
