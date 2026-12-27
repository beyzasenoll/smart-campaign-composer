package seed

// Letters such as "ş" and "ğ" and the long name at the end matter for SMS length.
var firstNames = []string{
	"Ahmet", "Ali", "Aslı", "Ayşe", "Berk", "Burak", "Can", "Cem", "Çağrı", "Deniz", "Derya",
	"Ece", "Elif", "Emre", "Esra", "Fatma", "Gizem", "Hakan", "Hüseyin", "İrem", "Kaan",
	"Kerem", "Lale", "Mehmet", "Melis", "Merve", "Murat", "Mustafa", "Nazlı", "Okan", "Onur",
	"Özge", "Pınar", "Selin", "Serkan", "Sibel", "Tolga", "Tuğba", "Umut", "Yasemin", "Yusuf", "Zeynep",
	"Muhammed Abdurrahman",
}

var lastNames = []string{
	"Acar", "Aksoy", "Arslan", "Aslan", "Aydın", "Bulut", "Çelik", "Çetin", "Demir", "Doğan",
	"Erdoğan", "Güler", "Güneş", "Kaplan", "Kara", "Kaya", "Kılıç", "Koç", "Korkmaz", "Kurt",
	"Öz", "Özdemir", "Özkan", "Öztürk", "Polat", "Şahin", "Şen", "Şimşek", "Taş", "Tekin",
	"Türk", "Uçar", "Ünal", "Yalçın", "Yavuz", "Yıldırım", "Yıldız", "Yılmaz", "Yüksel", "Zengin",
}

// Istanbul is chosen separately, because more people live there.
var otherCities = []string{
	"Adana", "Ankara", "Antalya", "Bursa", "Eskisehir", "Gaziantep", "Izmir", "Kayseri", "Konya",
}
