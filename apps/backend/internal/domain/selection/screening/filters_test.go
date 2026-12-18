package domain

import "testing"

func TestValidateFiltersBrowseMode(t *testing.T) {
	if err := validateFilters(QueryParams{"browse_mode": {"catalog"}}); err != nil {
		t.Fatalf("expected browse_mode=catalog to be valid, got %v", err)
	}
	if err := validateFilters(QueryParams{"browse_mode": {""}}); err != nil {
		t.Fatalf("expected empty browse_mode to be valid, got %v", err)
	}
	if err := validateFilters(QueryParams{"browse_mode": {"unknown"}}); err == nil {
		t.Fatal("expected invalid browse_mode to fail validation")
	}
}
