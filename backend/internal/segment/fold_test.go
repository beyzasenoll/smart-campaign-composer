package segment

import "testing"

func TestNamesCity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		text string
		city string
		want bool
	}{
		{"customers in Bursa", "Bursa", true},
		{"Bursa", "Bursa", true},
		{"Ankara,Bursa/Izmir", "Bursa", true},
		{"Bursa's best customers", "Bursa", true},
		{"ESKİŞEHİR", "Eskisehir", true},

		// Turkish endings, with and without an apostrophe.
		{"Bursa'da yaşayanlar", "Bursa", true},
		{"Bursa’daki müşteriler", "Bursa", true},
		{"Bursadaki müşteriler", "Bursa", true},
		{"Bursadakilere indirim", "Bursa", true},
		{"Bursadan alışveriş yapanlar", "Bursa", true},
		{"Bursaya kargo", "Bursa", true},
		{"Bursanın müşterileri", "Bursa", true},
		{"Bursayı unutma", "Bursa", true},
		{"Bursalı müşteriler", "Bursa", true},
		{"Bursalılara indirim", "Bursa", true},
		{"Bursalılardan", "Bursa", true},
		{"İstanbullulara indirim", "Istanbul", true},
		{"İstanbula kargo", "Istanbul", true},
		{"İstanbulun en iyileri", "Istanbul", true},
		{"Gaziantepten gelenler", "Gaziantep", true},
		{"İzmirde", "Izmir", true},
		{"İzmirlilere", "Izmir", true},

		// "Our", "your", "if you are from" and "while you are in".
		{"Ankaralılarımıza %20 indirim", "Ankara", true},
		{"İstanbullularımıza indirim", "Istanbul", true},
		{"Bursalılarımızdan", "Bursa", true},
		{"Bursamızda yeni mağaza", "Bursa", true},
		{"Bursamızdaki müşteriler", "Bursa", true},
		{"Bursamızdakilerimize", "Bursa", true},
		{"Bursanızda", "Bursa", true},
		{"Bursadakilerimize", "Bursa", true},
		{"canım İstanbulumda", "Istanbul", true},
		{"Ankaradayken uğrayın", "Ankara", true},
		{"Ankaralıysanız", "Ankara", true},
		{"Ankaradaysanız", "Ankara", true},
		{"Bursalılarla", "Bursa", true},

		// Other words.
		{"Bursary for students", "Bursa", false},
		{"Bursaries", "Bursa", false},
		{"Istanbulites", "Istanbul", false},
		{"NewBursa", "Bursa", false},
		{"Adanalyst", "Adana", false},
		{"customers in Ankara", "Bursa", false},
		{"", "Bursa", false},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			t.Parallel()
			if got := namesCity(tt.text, tt.city); got != tt.want {
				t.Errorf("namesCity(%q, %q) = %v, want %v", tt.text, tt.city, got, tt.want)
			}
		})
	}
}
