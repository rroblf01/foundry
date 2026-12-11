package formats

func init() {
	locales["hu"] = Format{
		Date: "Y. F j.", Time: "H:i", DateTime: "Y. F j. H:i",
		ShortDate: "Y.m.d.", ShortDateTime: "Y.m.d. H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"január", "február", "március", "április", "május", "június", "július", "augusztus", "szeptember", "október", "november", "december"},
		MonthsShort:   []string{"jan.", "febr.", "márc.", "ápr.", "máj.", "jún.", "júl.", "aug.", "szept.", "okt.", "nov.", "dec."},
		Weekdays:      []string{"vasárnap", "hétfő", "kedd", "szerda", "csütörtök", "péntek", "szombat"},
		WeekdaysShort: []string{"vas.", "hét.", "kedd", "sze.", "csüt.", "pén.", "szo."},
		AM:            "de.", PM: "du.", Midnight: "éjfél", Noon: "dél",
	}
	locales["fa"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "Y/m/d", ShortDateTime: "Y/m/d H:i", FirstDayOfWeek: 6,
		Decimal: "٫", Thousand: "٬", NumberGrouping: 3,
		Months:        []string{"ژانویه", "فوریه", "مارس", "آوریل", "مه", "ژوئن", "ژوئیه", "اوت", "سپتامبر", "اکتبر", "نوامبر", "دسامبر"},
		MonthsShort:   []string{"ژانویه", "فوریه", "مارس", "آوریل", "مه", "ژوئن", "ژوئیه", "اوت", "سپتامبر", "اکتبر", "نوامبر", "دسامبر"},
		Weekdays:      []string{"یکشنبه", "دوشنبه", "سه‌شنبه", "چهارشنبه", "پنجشنبه", "جمعه", "شنبه"},
		WeekdaysShort: []string{"یک", "دو", "سه", "چهار", "پنج", "جمعه", "شنبه"},
		AM:            "ق.ظ", PM: "ب.ظ", Midnight: "نیمه‌شب", Noon: "ظهر",
	}
	locales["bs"] = Format{
		Date: "j. F Y.", Time: "H:i", DateTime: "j. F Y., H:i",
		ShortDate: "d.m.Y.", ShortDateTime: "d.m.Y. H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"januar", "februar", "mart", "april", "maj", "juni", "juli", "august", "septembar", "oktobar", "novembar", "decembar"},
		MonthsShort:   []string{"jan", "feb", "mar", "apr", "maj", "jun", "jul", "aug", "sep", "okt", "nov", "dec"},
		Weekdays:      []string{"nedjelja", "ponedjeljak", "utorak", "srijeda", "četvrtak", "petak", "subota"},
		WeekdaysShort: []string{"ned", "pon", "uto", "sri", "čet", "pet", "sub"},
		AM:            "AM", PM: "PM", Midnight: "ponoć", Noon: "podne",
	}
	locales["lb"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"Januar", "Februar", "Mäerz", "Abrëll", "Mee", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"},
		MonthsShort:   []string{"Jan", "Feb", "Mäe", "Abr", "Mee", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Dez"},
		Weekdays:      []string{"Sonndeg", "Méindeg", "Dënschdeg", "Mëttwoch", "Donneschdeg", "Freideg", "Samschdeg"},
		WeekdaysShort: []string{"Son", "Méi", "Dën", "Mët", "Don", "Fre", "Sam"},
		AM:            "AM", PM: "PM", Midnight: "Mëtternuecht", Noon: "Mëtteg",
	}
	locales["eo"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "Y-m-d", ShortDateTime: "Y-m-d H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"januaro", "februaro", "marto", "aprilo", "majo", "junio", "julio", "aŭgusto", "septembro", "oktobro", "novembro", "decembro"},
		MonthsShort:   []string{"jan", "feb", "mar", "apr", "maj", "jun", "jul", "aŭg", "sep", "okt", "nov", "dec"},
		Weekdays:      []string{"dimanĉo", "lundo", "mardo", "merkredo", "ĵaŭdo", "vendredo", "sabato"},
		WeekdaysShort: []string{"dim", "lun", "mar", "mer", "ĵaŭ", "ven", "sab"},
		AM:            "AM", PM: "PM", Midnight: "noktomezo", Noon: "tagmezo",
	}
	locales["fo"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"januar", "februar", "mars", "apríl", "mai", "juni", "juli", "august", "september", "oktober", "november", "desember"},
		MonthsShort:   []string{"jan", "feb", "mar", "apr", "mai", "jun", "jul", "aug", "sep", "okt", "nov", "des"},
		Weekdays:      []string{"sunnudagur", "mánadagur", "týsdagur", "mikudagur", "hósdagur", "fríggjadagur", "leygardagur"},
		WeekdaysShort: []string{"sun", "mán", "týs", "mik", "hós", "frí", "ley"},
		AM:            "AM", PM: "PM", Midnight: "midnátt", Noon: "middagur",
	}
	locales["se"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"ođđajagemánnu", "guovvamánnu", "njukčamánnu", "cuoŋománnu", "miessemánnu", "geassemánnu", "suoidnemánnu", "borgemánnu", "čakčamánnu", "golggotmánnu", "skábmamánnu", "juovlamánnu"},
		MonthsShort:   []string{"ođđj", "guov", "njuk", "cuoŋ", "mies", "geas", "suoi", "borg", "čakč", "golg", "skáb", "juov"},
		Weekdays:      []string{"sotnabeaivi", "vuossárga", "maŋŋebárga", "gaskavahkku", "duorasdat", "bearjadat", "lávvardat"},
		WeekdaysShort: []string{"sotn", "vuos", "maŋ", "gask", "duor", "bear", "láv"},
		AM:            "AM", PM: "PM", Midnight: "gaskaija", Noon: "gaskabeaivi",
	}
	locales["gd"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Am Faoilleach", "An Gearran", "Am Màrt", "An Giblean", "An Cèitean", "An t-Ògmhios", "An t-Iuchar", "An Lùnastal", "An t-Sultain", "An Dàmhair", "An t-Samhain", "An Dùbhlachd"},
		MonthsShort:   []string{"Faoi", "Gear", "Màrt", "Gibl", "Cèit", "Ògmh", "Iuch", "Lùn", "Sult", "Dàmh", "Samh", "Dùbh"},
		Weekdays:      []string{"Didòmhnaich", "Diluain", "Dimàirt", "Diciadain", "Diardaoin", "Dihaoine", "Disathairne"},
		WeekdaysShort: []string{"Did", "Dil", "Dim", "Dic", "Dia", "Dih", "Dis"},
		AM:            "AM", PM: "PM", Midnight: "meadhan-oidhche", Noon: "meadhan-latha",
	}
	locales["la"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"Ianuarius", "Februarius", "Martius", "Aprilis", "Maius", "Iunius", "Iulius", "Augustus", "September", "October", "November", "December"},
		MonthsShort:   []string{"Ian", "Feb", "Mar", "Apr", "Mai", "Iun", "Iul", "Aug", "Sep", "Oct", "Nov", "Dec"},
		Weekdays:      []string{"dies Solis", "dies Lunae", "dies Martis", "dies Mercurii", "dies Iovis", "dies Veneris", "dies Saturni"},
		WeekdaysShort: []string{"Sol", "Lun", "Mar", "Mer", "Iov", "Ven", "Sat"},
		AM:            "AM", PM: "PM", Midnight: "media nox", Noon: "meridies",
	}
}
