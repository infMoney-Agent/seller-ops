package gormrepo

import (
	"reflect"
	"testing"
)

func TestExtractSearchASINs(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "multiline pasted asins",
			raw:  "B0FCMHJM84\nB0GP67K4Q9\nB083SCJ8G8\nB0G46TCZKV\nB0FWBVSRXQ\nB0GHRNTM3R\nB0FLXBKWT1\nB0DH4WX5QV",
			want: []string{
				"B0FCMHJM84",
				"B0GP67K4Q9",
				"B083SCJ8G8",
				"B0G46TCZKV",
				"B0FWBVSRXQ",
				"B0GHRNTM3R",
				"B0FLXBKWT1",
				"B0DH4WX5QV",
			},
		},
		{
			name: "concatenated b0 asins and dedup",
			raw:  "b0fcmhjm84B0GP67K4Q9B0FCMHJM84",
			want: []string{"B0FCMHJM84", "B0GP67K4Q9"},
		},
		{
			name: "ignore pure alpha 10-letter english words",
			raw:  "Waterproof Compatible LaundryBag",
			want: nil,
		},
		{
			name: "amazon url and punctuation",
			raw:  "https://www.amazon.com/dp/B0FCMHJM84, B0GP67K4Q9;",
			want: []string{"B0FCMHJM84", "B0GP67K4Q9"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractSearchASINs(tc.raw)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ExtractSearchASINs(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}
