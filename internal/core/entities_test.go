package core

import (
	"reflect"
	"testing"
)

func TestEntityAliasStoreMatchAndExpand(t *testing.T) {
	var reg EntityAliasStore
	reg.Register("Amazon Web Services", "AWS", "aws-prod", "AWS")

	matched := reg.MatchCanonicalEntities("Deployed billing to aws-prod cluster")
	if !reflect.DeepEqual(matched, []string{"Amazon Web Services"}) {
		t.Fatalf("unexpected matched entities: %+v", matched)
	}
	if none := reg.MatchCanonicalEntities("laws and flaws"); len(none) != 0 {
		t.Fatalf("word-boundary guard failed, matched: %+v", none)
	}
	expanded := reg.ExpandEntity("aws")
	want := []string{"Amazon Web Services", "AWS", "aws-prod"}
	if !reflect.DeepEqual(expanded, want) {
		t.Fatalf("expected expanded %v, got %v", want, expanded)
	}
}
