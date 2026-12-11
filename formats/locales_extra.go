package formats

func init() {
	locales["uk"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"січень", "лютий", "березень", "квітень", "травень", "червень", "липень", "серпень", "вересень", "жовтень", "листопад", "грудень"},
		MonthsShort:   []string{"січ", "лют", "бер", "кві", "тра", "чер", "лип", "сер", "вер", "жов", "лис", "гру"},
		Weekdays:      []string{"неділя", "понеділок", "вівторок", "середа", "четвер", "п'ятниця", "субота"},
		WeekdaysShort: []string{"нд", "пн", "вт", "ср", "чт", "пт", "сб"},
		AM:            "AM", PM: "PM", Midnight: "опівночі", Noon: "полудень",
	}
	locales["bg"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"януари", "февруари", "март", "април", "май", "юни", "юли", "август", "септември", "октомври", "ноември", "декември"},
		MonthsShort:   []string{"яну", "фев", "мар", "апр", "май", "юни", "юли", "авг", "сеп", "окт", "ное", "дек"},
		Weekdays:      []string{"неделя", "понеделник", "вторник", "сряда", "четвъртък", "петък", "събота"},
		WeekdaysShort: []string{"нд", "пн", "вт", "ср", "чт", "пт", "сб"},
		AM:            "AM", PM: "PM", Midnight: "полунощ", Noon: "обед",
	}
	locales["sk"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"január", "február", "marec", "apríl", "máj", "jún", "júl", "august", "september", "október", "november", "december"},
		MonthsShort:   []string{"jan", "feb", "mar", "apr", "máj", "jún", "júl", "aug", "sep", "okt", "nov", "dec"},
		Weekdays:      []string{"nedeľa", "pondelok", "utorok", "streda", "štvrtok", "piatok", "sobota"},
		WeekdaysShort: []string{"ne", "po", "ut", "st", "št", "pi", "so"},
		AM:            "AM", PM: "PM", Midnight: "polnoc", Noon: "poludnie",
	}
	locales["nb"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"januar", "februar", "mars", "april", "mai", "juni", "juli", "august", "september", "oktober", "november", "desember"},
		MonthsShort:   []string{"jan", "feb", "mar", "apr", "mai", "jun", "jul", "aug", "sep", "okt", "nov", "des"},
		Weekdays:      []string{"søndag", "mandag", "tirsdag", "onsdag", "torsdag", "fredag", "lørdag"},
		WeekdaysShort: []string{"søn", "man", "tir", "ons", "tor", "fre", "lør"},
		AM:            "AM", PM: "PM", Midnight: "midnatt", Noon: "middag",
	}
	locales["no"] = locales["nb"]
	locales["ca"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"gener", "febrer", "març", "abril", "maig", "juny", "juliol", "agost", "setembre", "octubre", "novembre", "desembre"},
		MonthsShort:   []string{"gen", "feb", "març", "abr", "maig", "juny", "jul", "ago", "set", "oct", "nov", "des"},
		Weekdays:      []string{"diumenge", "dilluns", "dimarts", "dimecres", "dijous", "divendres", "dissabte"},
		WeekdaysShort: []string{"dg", "dl", "dt", "dc", "dj", "dv", "ds"},
		AM:            "AM", PM: "PM", Midnight: "mitjanit", Noon: "migdia",
	}
	locales["gl"] = Format{
		Date: `j \d\e F \d\e Y`, Time: "H:i", DateTime: `j \d\e F \d\e Y, H:i`,
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"xaneiro", "febreiro", "marzo", "abril", "maio", "xuño", "xullo", "agosto", "setembro", "outubro", "novembro", "decembro"},
		MonthsShort:   []string{"xan", "feb", "mar", "abr", "mai", "xuñ", "xul", "ago", "set", "out", "nov", "dec"},
		Weekdays:      []string{"domingo", "luns", "martes", "mércores", "xoves", "venres", "sábado"},
		WeekdaysShort: []string{"dom", "luns", "mar", "mér", "xov", "ven", "sáb"},
		AM:            "AM", PM: "PM", Midnight: "medianoite", Noon: "mediodía",
	}
	locales["eu"] = Format{
		Date: "Y F j", Time: "H:i", DateTime: "Y F j, H:i",
		ShortDate: "Y/m/d", ShortDateTime: "Y/m/d H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"urtarrila", "otsaila", "martxoa", "apirila", "maiatza", "ekaina", "uztaila", "abuztua", "iraila", "urria", "azaroa", "abendua"},
		MonthsShort:   []string{"urt", "ots", "mar", "api", "mai", "eka", "uzt", "abu", "ira", "urr", "aza", "abe"},
		Weekdays:      []string{"igandea", "astelehena", "asteartea", "asteazkena", "osteguna", "ostirala", "larunbata"},
		WeekdaysShort: []string{"ig", "al", "ar", "az", "og", "or", "lr"},
		AM:            "AM", PM: "PM", Midnight: "gauerdia", Noon: "eguerdia",
	}
	locales["af"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "Y-m-d", ShortDateTime: "Y-m-d H:i", FirstDayOfWeek: 0,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"Januarie", "Februarie", "Maart", "April", "Mei", "Junie", "Julie", "Augustus", "September", "Oktober", "November", "Desember"},
		MonthsShort:   []string{"Jan", "Feb", "Mrt", "Apr", "Mei", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Des"},
		Weekdays:      []string{"Sondag", "Maandag", "Dinsdag", "Woensdag", "Donderdag", "Vrydag", "Saterdag"},
		WeekdaysShort: []string{"So", "Ma", "Di", "Wo", "Do", "Vr", "Sa"},
		AM:            "AM", PM: "PM", Midnight: "middernag", Noon: "middag",
	}
	locales["sq"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"janar", "shkurt", "mars", "prill", "maj", "qershor", "korrik", "gusht", "shtator", "tetor", "nëntor", "dhjetor"},
		MonthsShort:   []string{"jan", "shk", "mar", "pri", "maj", "qer", "kor", "gus", "sht", "tet", "nën", "dhj"},
		Weekdays:      []string{"e diel", "e hënë", "e martë", "e mërkurë", "e enjte", "e premte", "e shtunë"},
		WeekdaysShort: []string{"Die", "Hën", "Mar", "Mër", "Enj", "Pre", "Sht"},
		AM:            "AM", PM: "PM", Midnight: "mesnatë", Noon: "mesditë",
	}
	locales["sr"] = Format{
		Date: "j. F Y.", Time: "H:i", DateTime: "j. F Y., H:i",
		ShortDate: "d.m.Y.", ShortDateTime: "d.m.Y. H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"јануар", "фебруар", "март", "април", "мај", "јун", "јул", "август", "септембар", "октобар", "новембар", "децембар"},
		MonthsShort:   []string{"јан", "феб", "мар", "апр", "мај", "јун", "јул", "авг", "сеп", "окт", "нов", "дец"},
		Weekdays:      []string{"недеља", "понедељак", "уторак", "среда", "четвртак", "петак", "субота"},
		WeekdaysShort: []string{"нед", "пон", "уто", "сре", "чет", "пет", "суб"},
		AM:            "AM", PM: "PM", Midnight: "поноћ", Noon: "подне",
	}
	locales["hr"] = Format{
		Date: "j. F Y.", Time: "H:i", DateTime: "j. F Y., H:i",
		ShortDate: "d.m.Y.", ShortDateTime: "d.m.Y. H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"siječanj", "veljača", "ožujak", "travanj", "svibanj", "lipanj", "srpanj", "kolovoz", "rujan", "listopad", "studeni", "prosinac"},
		MonthsShort:   []string{"sij", "velj", "ožu", "tra", "svi", "lip", "srp", "kol", "ruj", "lis", "stu", "pro"},
		Weekdays:      []string{"nedjelja", "ponedjeljak", "utorak", "srijeda", "četvrtak", "petak", "subota"},
		WeekdaysShort: []string{"ned", "pon", "uto", "sri", "čet", "pet", "sub"},
		AM:            "AM", PM: "PM", Midnight: "ponoć", Noon: "podne",
	}
	locales["et"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"jaanuar", "veebruar", "märts", "aprill", "mai", "juuni", "juuli", "august", "september", "oktoober", "november", "detsember"},
		MonthsShort:   []string{"jaan", "veebr", "märts", "apr", "mai", "juuni", "juuli", "aug", "sept", "okt", "nov", "dets"},
		Weekdays:      []string{"pühapäev", "esmaspäev", "teisipäev", "kolmapäev", "neljapäev", "reede", "laupäev"},
		WeekdaysShort: []string{"P", "E", "T", "K", "N", "R", "L"},
		AM:            "AM", PM: "PM", Midnight: "kesköö", Noon: "keskpäev",
	}
	locales["lt"] = Format{
		Date: "Y F j", Time: "H:i", DateTime: "Y F j, H:i",
		ShortDate: "Y-m-d", ShortDateTime: "Y-m-d H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"sausis", "vasaris", "kovas", "balandis", "gegužė", "birželis", "liepa", "rugpjūtis", "rugsėjis", "spalis", "lapkritis", "gruodis"},
		MonthsShort:   []string{"saus.", "vas.", "kov.", "bal.", "geg.", "birž.", "liep.", "rugp.", "rugs.", "spal.", "lapkr.", "gruod."},
		Weekdays:      []string{"sekmadienis", "pirmadienis", "antradienis", "trečiadienis", "ketvirtadienis", "penktadienis", "šeštadienis"},
		WeekdaysShort: []string{"sekm.", "pirm.", "ant.", "treč.", "ketv.", "penkt.", "šešt."},
		AM:            "AM", PM: "PM", Midnight: "vidurnaktis", Noon: "vidurdienis",
	}
	locales["lv"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"janvāris", "februāris", "marts", "aprīlis", "maijs", "jūnijs", "jūlijs", "augusts", "septembris", "oktobris", "novembris", "decembris"},
		MonthsShort:   []string{"janv.", "febr.", "marts", "apr.", "maijs", "jūn.", "jūl.", "aug.", "sept.", "okt.", "nov.", "dec."},
		Weekdays:      []string{"svētdiena", "pirmdiena", "otrdiena", "trešdiena", "ceturtdiena", "piektdiena", "sestdiena"},
		WeekdaysShort: []string{"svētd.", "pirmd.", "otrd.", "trešd.", "ceturtd.", "piektd.", "sestd."},
		AM:            "AM", PM: "PM", Midnight: "pusnakts", Noon: "pusdienlaiks",
	}
	locales["sl"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d. m. Y", ShortDateTime: "d. m. Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"januar", "februar", "marec", "april", "maj", "junij", "julij", "avgust", "september", "oktober", "november", "december"},
		MonthsShort:   []string{"jan.", "feb.", "mar.", "apr.", "maj", "jun.", "jul.", "avg.", "sep.", "okt.", "nov.", "dec."},
		Weekdays:      []string{"nedelja", "ponedeljek", "torek", "sreda", "četrtek", "petek", "sobota"},
		WeekdaysShort: []string{"ned.", "pon.", "tor.", "sre.", "čet.", "pet.", "sob."},
		AM:            "AM", PM: "PM", Midnight: "polnoč", Noon: "poldne",
	}
	locales["ga"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Eanáir", "Feabhra", "Márta", "Aibreán", "Bealtaine", "Meitheamh", "Iúil", "Lúnasa", "Meán Fómhair", "Deireadh Fómhair", "Samhain", "Nollaig"},
		MonthsShort:   []string{"Ean.", "Feabh.", "Márta", "Aibr.", "Beal.", "Meith.", "Iúil", "Lún.", "MFómh", "DFómh", "Samh.", "Noll."},
		Weekdays:      []string{"Dé Domhnaigh", "Dé Luain", "Dé Máirt", "Dé Céadaoin", "Déardaoin", "Dé hAoine", "Dé Sathairn"},
		WeekdaysShort: []string{"Domh.", "Luan", "Máirt", "Céad.", "Déar.", "Aoine", "Sath."},
		AM:            "AM", PM: "PM", Midnight: "meán oíche", Noon: "meán lae",
	}
	locales["cy"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Ionawr", "Chwefror", "Mawrth", "Ebrill", "Mai", "Mehefin", "Gorffennaf", "Awst", "Medi", "Hydref", "Tachwedd", "Rhagfyr"},
		MonthsShort:   []string{"Ion.", "Chwef.", "Maw.", "Ebr.", "Mai", "Meh.", "Gorff.", "Awst", "Medi", "Hyd.", "Tach.", "Rhag."},
		Weekdays:      []string{"Dydd Sul", "Dydd Llun", "Dydd Mawrth", "Dydd Mercher", "Dydd Iau", "Dydd Gwener", "Dydd Sadwrn"},
		WeekdaysShort: []string{"Sul", "Llun", "Maw.", "Mer.", "Iau", "Gwe.", "Sad."},
		AM:            "AM", PM: "PM", Midnight: "hanner nos", Noon: "hanner dydd",
	}
	locales["br"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"Genver", "C'hwevrer", "Meurzh", "Ebrel", "Mae", "Mezheven", "Gouere", "Eost", "Gwengolo", "Here", "Du", "Kerzu"},
		MonthsShort:   []string{"Gen.", "C'hwe.", "Meur.", "Ebr.", "Mae", "Mezh.", "Goue.", "Eost", "Gwen.", "Here", "Du", "Kzu."},
		Weekdays:      []string{"Sul", "Lun", "Meurzh", "Merc'her", "Yaou", "Gwener", "Sadorn"},
		WeekdaysShort: []string{"Sul", "Lun", "Meur.", "Mer.", "Yaou", "Gwe.", "Sad."},
		AM:            "AM", PM: "PM", Midnight: "hanternoz", Noon: "kreisteiz",
	}
	locales["mt"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Jannar", "Frar", "Marzu", "April", "Mejju", "Ġunju", "Lulju", "Awwissu", "Settembru", "Ottubru", "Novembru", "Diċembru"},
		MonthsShort:   []string{"Jan", "Fra", "Mar", "Apr", "Mej", "Ġun", "Lul", "Aww", "Set", "Ott", "Nov", "Diċ"},
		Weekdays:      []string{"Il-Ħadd", "It-Tnejn", "It-Tlieta", "L-Erbgħa", "Il-Ħamis", "Il-Ġimgħa", "Is-Sibt"},
		WeekdaysShort: []string{"Ħad", "Tne", "Tli", "Erb", "Ħam", "Ġim", "Sib"},
		AM:            "AM", PM: "PM", Midnight: "nofsillejl", Noon: "nofsinhar",
	}
	locales["is"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"janúar", "febrúar", "mars", "apríl", "maí", "júní", "júlí", "ágúst", "september", "október", "nóvember", "desember"},
		MonthsShort:   []string{"jan.", "feb.", "mar.", "apr.", "maí", "jún.", "júl.", "ágú.", "sep.", "okt.", "nóv.", "des."},
		Weekdays:      []string{"sunnudagur", "mánudagur", "þriðjudagur", "miðvikudagur", "fimmtudagur", "föstudagur", "laugardagur"},
		WeekdaysShort: []string{"sun.", "mán.", "þri.", "mið.", "fim.", "fös.", "lau."},
		AM:            "AM", PM: "PM", Midnight: "miðnætti", Noon: "hádegi",
	}
	locales["mk"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"јануари", "февруари", "март", "април", "мај", "јуни", "јули", "август", "септември", "октомври", "ноември", "декември"},
		MonthsShort:   []string{"јан.", "фев.", "мар.", "апр.", "мај", "јун.", "јул.", "авг.", "септ.", "окт.", "ноем.", "дек."},
		Weekdays:      []string{"недела", "понеделник", "вторник", "среда", "четврток", "петок", "сабота"},
		WeekdaysShort: []string{"нед.", "пон.", "вто.", "сре.", "чет.", "пет.", "саб."},
		AM:            "AM", PM: "PM", Midnight: "полноќ", Noon: "пладне",
	}
	locales["be"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"студзень", "люты", "сакавік", "красавік", "май", "чэрвень", "ліпень", "жнівень", "верасень", "кастрычнік", "лістапад", "снежань"},
		MonthsShort:   []string{"сту", "лют", "сак", "кра", "май", "чэр", "ліп", "жні", "вер", "кас", "ліс", "сне"},
		Weekdays:      []string{"нядзеля", "панядзелак", "аўторак", "серада", "чацвер", "пятніца", "субота"},
		WeekdaysShort: []string{"нд", "пн", "аў", "ср", "чц", "пт", "сб"},
		AM:            "AM", PM: "PM", Midnight: "поўнач", Noon: "поўдзень",
	}

}
