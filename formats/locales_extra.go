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

	locales["bn"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"জানুয়ারি", "ফেব্রুয়ারি", "মার্চ", "এপ্রিল", "মে", "জুন", "জুলাই", "আগস্ট", "সেপ্টেম্বর", "অক্টোবর", "নভেম্বর", "ডিসেম্বর"},
		MonthsShort:   []string{"জানু", "ফেব", "মার্চ", "এপ্রি", "মে", "জুন", "জুলা", "আগ", "সেপ্ট", "অক্টো", "নভে", "ডিসে"},
		Weekdays:      []string{"রবিবার", "সোমবার", "মঙ্গলবার", "বুধবার", "বৃহস্পতিবার", "শুক্রবার", "শনিবার"},
		WeekdaysShort: []string{"রবি", "সোম", "মঙ্গল", "বুধ", "বৃহ", "শুক্র", "শনি"},
		AM:            "পূর্বাহ্ণ", PM: "অপরাহ্ণ", Midnight: "মধ্যরাত", Noon: "দুপুর",
	}
	locales["ur"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"جنوری", "فروری", "مارچ", "اپریل", "مئی", "جون", "جولائی", "اگست", "ستمبر", "اکتوبر", "نومبر", "دسمبر"},
		MonthsShort:   []string{"جنوری", "فروری", "مارچ", "اپریل", "مئی", "جون", "جولائی", "اگست", "ستمبر", "اکتوبر", "نومبر", "دسمبر"},
		Weekdays:      []string{"اتوار", "پیر", "منگل", "بدھ", "جمعرات", "جمعہ", "ہفتہ"},
		WeekdaysShort: []string{"اتوار", "پیر", "منگل", "بدھ", "جمعرات", "جمعہ", "ہفتہ"},
		AM:            "صبح", PM: "شام", Midnight: "آدھی رات", Noon: "دوپہر",
	}
	locales["ta"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"ஜனவரி", "பிப்ரவரி", "மார்ச்", "ஏப்ரல்", "மே", "ஜூன்", "ஜூலை", "ஆகஸ்ட்", "செப்டம்பர்", "அக்டோபர்", "நவம்பர்", "டிசம்பர்"},
		MonthsShort:   []string{"ஜன.", "பிப்.", "மார்.", "ஏப்.", "மே", "ஜூன்", "ஜூலை", "ஆக.", "செப்.", "அக்.", "நவ.", "டிச."},
		Weekdays:      []string{"ஞாயிறு", "திங்கள்", "செவ்வாய்", "புதன்", "வியாழன்", "வெள்ளி", "சனி"},
		WeekdaysShort: []string{"ஞாயி.", "திங்.", "செவ்.", "புத.", "வியா.", "வெள்.", "சனி"},
		AM:            "மு.ப.", PM: "பி.ப.", Midnight: "நள்ளிரவு", Noon: "நண்பகல்",
	}
	locales["te"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"జనవరి", "ఫిబ్రవరి", "మార్చి", "ఏప్రిల్", "మే", "జూన్", "జూలై", "ఆగస్టు", "సెప్టెంబర్", "అక్టోబర్", "నవంబర్", "డిసెంబర్"},
		MonthsShort:   []string{"జన.", "ఫిబ్ర.", "మార్చి", "ఏప్రి.", "మే", "జూన్", "జూలై", "ఆగ.", "సెప్టెం.", "అక్టో.", "నవం.", "డిసెం."},
		Weekdays:      []string{"ఆదివారం", "సోమవారం", "మంగళవారం", "బుధవారం", "గురువారం", "శుక్రవారం", "శనివారం"},
		WeekdaysShort: []string{"ఆది", "సోమ", "మంగళ", "బుధ", "గురు", "శుక్ర", "శని"},
		AM:            "ఉదయం", PM: "సాయంత్రం", Midnight: "అర్ధరాత్రి", Noon: "మధ్యాహ్నం",
	}
	locales["ml"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"ജനുവരി", "ഫെബ്രുവരി", "മാർച്ച്", "ഏപ്രിൽ", "മേയ്", "ജൂൺ", "ജൂലൈ", "ഓഗസ്റ്റ്", "സെപ്റ്റംബർ", "ഒക്ടോബർ", "നവംബർ", "ഡിസംബർ"},
		MonthsShort:   []string{"ജനു.", "ഫെബ്രു.", "മാർ.", "ഏപ്രി.", "മേയ്", "ജൂൺ", "ജൂലൈ", "ഓഗ.", "സെപ്റ്റം.", "ഒക്ടോ.", "നവം.", "ഡിസം."},
		Weekdays:      []string{"ഞായറാഴ്ച", "തിങ്കളാഴ്ച", "ചൊവ്വാഴ്ച", "ബുധനാഴ്ച", "വ്യാഴാഴ്ച", "വെള്ളിയാഴ്ച", "ശനിയാഴ്ച"},
		WeekdaysShort: []string{"ഞായർ", "തിങ്കൾ", "ചൊവ്വ", "ബുധൻ", "വ്യാഴം", "വെള്ളി", "ശനി"},
		AM:            "രാവിലെ", PM: "വൈകുന്നേരം", Midnight: "അർദ്ധരാത്രി", Noon: "ഉച്ചയ്ക്ക്",
	}
	locales["kn"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"ಜನವರಿ", "ಫೆಬ್ರವರಿ", "ಮಾರ್ಚ್", "ಏಪ್ರಿಲ್", "ಮೇ", "ಜೂನ್", "ಜುಲೈ", "ಆಗಸ್ಟ್", "ಸೆಪ್ಟೆಂಬರ್", "ಅಕ್ಟೋಬರ್", "ನವೆಂಬರ್", "ಡಿಸೆಂಬರ್"},
		MonthsShort:   []string{"ಜನ.", "ಫೆಬ್ರ.", "ಮಾರ್ಚ್", "ಏಪ್ರಿ.", "ಮೇ", "ಜೂನ್", "ಜುಲೈ", "ಆಗ.", "ಸೆಪ್ಟೆಂ.", "ಅಕ್ಟೋ.", "ನವೆಂ.", "ಡಿಸೆಂ."},
		Weekdays:      []string{"ಭಾನುವಾರ", "ಸೋಮವಾರ", "ಮಂಗಳವಾರ", "ಬುಧವಾರ", "ಗುರುವಾರ", "ಶುಕ್ರವಾರ", "ಶನಿವಾರ"},
		WeekdaysShort: []string{"ಭಾನು", "ಸೋಮ", "ಮಂಗಳ", "ಬುಧ", "ಗುರು", "ಶುಕ್ರ", "ಶನಿ"},
		AM:            "ಪೂರ್ವಾಹ್ನ", PM: "ಅಪರಾಹ್ನ", Midnight: "ಮಧ್ಯರಾತ್ರಿ", Noon: "ಮಧ್ಯಾಹ್ನ",
	}
	locales["gu"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"જાન્યુઆરી", "ફેબ્રુઆરી", "માર્ચ", "એપ્રિલ", "મે", "જૂન", "જુલાઈ", "ઑગસ્ટ", "સપ્ટેમ્બર", "ઑક્ટોબર", "નવેમ્બર", "ડિસેમ્બર"},
		MonthsShort:   []string{"જાન્યુ.", "ફેબ્રુ.", "માર્ચ", "એપ્રિ.", "મે", "જૂન", "જુલા.", "ઑગ.", "સપ્ટે.", "ઑક્ટો.", "નવે.", "ડિસે."},
		Weekdays:      []string{"રવિવાર", "સોમવાર", "મંગળવાર", "બુધવાર", "ગુરુવાર", "શુક્રવાર", "શનિવાર"},
		WeekdaysShort: []string{"રવિ", "સોમ", "મંગળ", "બુધ", "ગુરુ", "શુક્ર", "શનિ"},
		AM:            "પૂર્વ મધ્યાહ્ન", PM: "ઉત્તર મધ્યાહ્ન", Midnight: "મધ્યરાત્રિ", Noon: "બપોર",
	}
	locales["mr"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"जानेवारी", "फेब्रुवारी", "मार्च", "एप्रिल", "मे", "जून", "जुलै", "ऑगस्ट", "सप्टेंबर", "ऑक्टोबर", "नोव्हेंबर", "डिसेंबर"},
		MonthsShort:   []string{"जाने.", "फेब्रु.", "मार्च", "एप्रि.", "मे", "जून", "जुलै", "ऑग.", "सप्टें.", "ऑक्टो.", "नोव्हें.", "डिसें."},
		Weekdays:      []string{"रविवार", "सोमवार", "मंगळवार", "बुधवार", "गुरुवार", "शुक्रवार", "शनिवार"},
		WeekdaysShort: []string{"रवि", "सोम", "मंगळ", "बुध", "गुरु", "शुक्र", "शनि"},
		AM:            "म.पू.", PM: "म.उ.", Midnight: "मध्यरात्र", Noon: "दुपार",
	}
	locales["pa"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"ਜਨਵਰੀ", "ਫ਼ਰਵਰੀ", "ਮਾਰਚ", "ਅਪ੍ਰੈਲ", "ਮਈ", "ਜੂਨ", "ਜੁਲਾਈ", "ਅਗਸਤ", "ਸਤੰਬਰ", "ਅਕਤੂਬਰ", "ਨਵੰਬਰ", "ਦਸੰਬਰ"},
		MonthsShort:   []string{"ਜਨ.", "ਫ਼ਰ.", "ਮਾਰਚ", "ਅਪ੍ਰੈ.", "ਮਈ", "ਜੂਨ", "ਜੁਲਾ.", "ਅਗ.", "ਸਤੰ.", "ਅਕਤੂ.", "ਨਵੰ.", "ਦਸੰ."},
		Weekdays:      []string{"ਐਤਵਾਰ", "ਸੋਮਵਾਰ", "ਮੰਗਲਵਾਰ", "ਬੁੱਧਵਾਰ", "ਵੀਰਵਾਰ", "ਸ਼ੁੱਕਰਵਾਰ", "ਸ਼ਨਿੱਚਰਵਾਰ"},
		WeekdaysShort: []string{"ਐਤ", "ਸੋਮ", "ਮੰਗਲ", "ਬੁੱਧ", "ਵੀਰ", "ਸ਼ੁੱਕਰ", "ਸ਼ਨਿੱਚਰ"},
		AM:            "ਸਵੇਰੇ", PM: "ਸ਼ਾਮ", Midnight: "ਅੱਧੀ ਰਾਤ", Noon: "ਦੁਪਹਿਰ",
	}
	locales["sw"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Januari", "Februari", "Machi", "Aprili", "Mei", "Juni", "Julai", "Agosti", "Septemba", "Oktoba", "Novemba", "Desemba"},
		MonthsShort:   []string{"Jan", "Feb", "Mac", "Apr", "Mei", "Jun", "Jul", "Ago", "Sep", "Okt", "Nov", "Des"},
		Weekdays:      []string{"Jumapili", "Jumatatu", "Jumanne", "Jumatano", "Alhamisi", "Ijumaa", "Jumamosi"},
		WeekdaysShort: []string{"Jpi", "Jtt", "Jnn", "Jtn", "Alh", "Iju", "Jms"},
		AM:            "AM", PM: "PM", Midnight: "usiku wa manane", Noon: "adhuhuri",
	}
	locales["ms"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Januari", "Februari", "Mac", "April", "Mei", "Jun", "Julai", "Ogos", "September", "Oktober", "November", "Disember"},
		MonthsShort:   []string{"Jan", "Feb", "Mac", "Apr", "Mei", "Jun", "Jul", "Ogos", "Sep", "Okt", "Nov", "Dis"},
		Weekdays:      []string{"Ahad", "Isnin", "Selasa", "Rabu", "Khamis", "Jumaat", "Sabtu"},
		WeekdaysShort: []string{"Ahd", "Isn", "Sel", "Rab", "Kha", "Jum", "Sab"},
		AM:            "PG", PM: "PTG", Midnight: "tengah malam", Noon: "tengah hari",
	}
	locales["fil"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Enero", "Pebrero", "Marso", "Abril", "Mayo", "Hunyo", "Hulyo", "Agosto", "Setyembre", "Oktubre", "Nobyembre", "Disyembre"},
		MonthsShort:   []string{"Ene", "Peb", "Mar", "Abr", "May", "Hun", "Hul", "Ago", "Set", "Okt", "Nob", "Dis"},
		Weekdays:      []string{"Linggo", "Lunes", "Martes", "Miyerkules", "Huwebes", "Biyernes", "Sabado"},
		WeekdaysShort: []string{"Lin", "Lun", "Mar", "Miy", "Huw", "Biy", "Sab"},
		AM:            "AM", PM: "PM", Midnight: "hatinggabi", Noon: "tanghali",
	}

}
