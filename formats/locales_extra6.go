package formats

func init() {
	locales["fy"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d-m-Y", ShortDateTime: "d-m-Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"jannewaris", "febrewaris", "maart", "april", "maaie", "juny", "july", "augustus", "septimber", "oktober", "novimber", "desimber"},
		MonthsShort:   []string{"jan", "feb", "mrt", "apr", "mai", "jun", "jul", "aug", "sep", "okt", "nov", "des"},
		Weekdays:      []string{"snein", "moandei", "tiisdei", "woansdei", "tongersdei", "freed", "sneon"},
		WeekdaysShort: []string{"si", "mo", "ti", "wo", "to", "fr", "so"},
		AM:            "AM", PM: "PM", Midnight: "middernacht", Noon: "middei",
	}
	locales["oc"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"genièr", "febrièr", "març", "abril", "mai", "junh", "julhet", "agost", "setembre", "octòbre", "novembre", "decembre"},
		MonthsShort:   []string{"gen", "feb", "mar", "abr", "mai", "jun", "jul", "ago", "set", "oct", "nov", "dec"},
		Weekdays:      []string{"dimenge", "diluns", "dimars", "dimècres", "dijòus", "divendres", "dissabte"},
		WeekdaysShort: []string{"dg", "dl", "dm", "dc", "dj", "dv", "ds"},
		AM:            "AM", PM: "PM", Midnight: "mièjanuèch", Noon: "miègjorn",
	}
	locales["rm"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: "'", NumberGrouping: 3,
		Months:        []string{"schaner", "favrer", "mars", "avrigl", "matg", "zercladur", "fanadur", "avust", "settember", "october", "november", "december"},
		MonthsShort:   []string{"sch", "fav", "mar", "avr", "mat", "zer", "fan", "avu", "set", "oct", "nov", "dec"},
		Weekdays:      []string{"dumengia", "glindesdi", "mardi", "mesemna", "gievgia", "venderdi", "sonda"},
		WeekdaysShort: []string{"du", "gl", "ma", "me", "gi", "ve", "so"},
		AM:            "AM", PM: "PM", Midnight: "mesanotg", Noon: "mezdi",
	}
	locales["sc"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"ghennàrgiu", "freàrgiu", "martzu", "abrile", "maju", "làmpadas", "trìulas", "austu", "cabudanni", "santugaine", "santandria", "nadale"},
		MonthsShort:   []string{"ghe", "fre", "mar", "abr", "maj", "làm", "trì", "aus", "cab", "sag", "sad", "nad"},
		Weekdays:      []string{"domìniga", "lunis", "martis", "mèrcuris", "giòbia", "chenàbura", "sàbadu"},
		WeekdaysShort: []string{"dom", "lun", "mar", "mèr", "giò", "che", "sàb"},
		AM:            "AM", PM: "PM", Midnight: "mesanote", Noon: "mesudie",
	}
}
