package formats

func init() {
	locales["co"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"ghjennaghju", "frivaghju", "marzu", "aprile", "maghju", "ghjugnu", "lugliu", "aostu", "settembre", "ottobre", "nuvembre", "dicembre"},
		MonthsShort:   []string{"ghje", "friv", "mar", "apr", "mag", "ghju", "lug", "aos", "set", "ott", "nuv", "dic"},
		Weekdays:      []string{"dumenica", "luni", "marti", "mercuri", "ghjovi", "venneri", "sàbatu"},
		WeekdaysShort: []string{"dum", "lun", "mar", "mer", "ghj", "ven", "sàb"},
		AM:            "AM", PM: "PM", Midnight: "mezanotte", Noon: "mezu ghjornu",
	}
	locales["ht"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 0,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"janvye", "fevriye", "mas", "avril", "me", "jen", "jiyè", "out", "septanm", "oktòb", "novanm", "desanm"},
		MonthsShort:   []string{"jan", "fev", "mas", "avr", "me", "jen", "jiy", "out", "sep", "okt", "nov", "des"},
		Weekdays:      []string{"dimanch", "lendi", "madi", "mèkredi", "jedi", "vandredi", "samdi"},
		WeekdaysShort: []string{"dim", "len", "mad", "mèk", "jed", "van", "sam"},
		AM:            "AM", PM: "PM", Midnight: "minwi", Noon: "midi",
	}
	locales["wo"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"Samwiye", "Fewriye", "Mars", "Awril", "Me", "Suwe", "Sulet", "Ut", "Sattumbar", "Oktobar", "Nowambar", "Desambar"},
		MonthsShort:   []string{"Sam", "Few", "Mar", "Awr", "Me", "Suw", "Sul", "Ut", "Sat", "Okt", "Now", "Des"},
		Weekdays:      []string{"Dibéer", "Altine", "Talaata", "Àllarba", "Alxamis", "Àjjuma", "Gaawu"},
		WeekdaysShort: []string{"Dib", "Alt", "Tal", "Àll", "Alx", "Àjj", "Gaa"},
		AM:            "AM", PM: "PM", Midnight: "guné", Noon: "bëccëg",
	}
	locales["ts"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"Sunguti", "Nyenyenyani", "Nyenyankulu", "Dzivamisoko", "Mudyaxihi", "Khotavuxika", "Mawuwani", "Mhawuri", "Ndzhati", "Nhlangula", "Hukuri", "N'wendzamhala"},
		MonthsShort:   []string{"Sun", "Nya", "Nya", "Dzi", "Mud", "Kho", "Maw", "Mha", "Ndz", "Nhl", "Huk", "N'w"},
		Weekdays:      []string{"Sonto", "Musumbhunuku", "Ravumbirhi", "Ravunharhu", "Ravumune", "Ravuntlhanu", "Mugqivela"},
		WeekdaysShort: []string{"Son", "Mus", "Rav", "Rav", "Rav", "Rav", "Mug"},
		AM:            "AM", PM: "PM", Midnight: "xin'wanga", Noon: "nhlikanhi",
	}
}
