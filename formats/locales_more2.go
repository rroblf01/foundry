package formats

func init() {
	locales["kw"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Genver", "Hwevrer", "Meurth", "Ebrel", "Me", "Metheven", "Gortheren", "Est", "Gwynngala", "Hedra", "Du", "Kevardhu"},
		MonthsShort:   []string{"Gen", "Hwe", "Meu", "Ebr", "Me", "Met", "Gor", "Est", "Gwy", "Hed", "Du", "Kev"},
		Weekdays:      []string{"dy' Sul", "dy' Lun", "dy' Meurth", "dy' Merher", "dy' Yow", "dy' Gwener", "dy' Sadorn"},
		WeekdaysShort: []string{"Sul", "Lun", "Meu", "Mer", "Yow", "Gwe", "Sad"},
		AM:            "AM", PM: "PM", Midnight: "hanternos", Noon: "hanterdydh",
	}
	locales["gv"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Jerrey-geuree", "Toshiaght-arree", "Mayrnt", "Averil", "Boaldyn", "Mean-souree", "Jerrey-souree", "Luanistyn", "Mean-fouyir", "Jerrey-fouyir", "Mee Houney", "Mee ny Nollick"},
		MonthsShort:   []string{"J-g", "T-ar", "May", "Ave", "Boa", "M-s", "J-s", "Lua", "M-f", "J-f", "M.H.", "M.N."},
		Weekdays:      []string{"Jedoonee", "Jelhein", "Jemayrt", "Jercean", "Jerdein", "Jeheiney", "Jesarn"},
		WeekdaysShort: []string{"Jed", "Jel", "Jem", "Jer", "Jrd", "Jeh", "Jes"},
		AM:            "AM", PM: "PM", Midnight: "mean-oie", Noon: "mean-laa",
	}
	locales["ti"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"ጥሪ", "ለካቲት", "መጋቢት", "ሚያዝያ", "ግንቦት", "ሰነ", "ሓምለ", "ነሓሰ", "መስከረም", "ጥቅምቲ", "ሕዳር", "ታሕሳስ"},
		MonthsShort:   []string{"ጥሪ", "ለካ", "መጋ", "ሚያ", "ግን", "ሰነ", "ሓም", "ነሓ", "መስ", "ጥቅ", "ሕዳ", "ታሕ"},
		Weekdays:      []string{"ሰንበት", "ሰኑይ", "ሰሉስ", "ረቡዕ", "ሓሙስ", "ዓርቢ", "ቀዳም"},
		WeekdaysShort: []string{"ሰን", "ሰኑ", "ሰሉ", "ረቡ", "ሓሙ", "ዓር", "ቀዳ"},
		AM:            "ንጉሆ", PM: "ድሕር ሰዓት", Midnight: "ፍርቂ ለይቲ", Noon: "ፍርቂ መዓልቲ",
	}
	locales["om"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Amajjii", "Guraandhala", "Bitooteessa", "Elba", "Caamsa", "Waxabajjii", "Adooleessa", "Hagayya", "Fuulbana", "Onkololeessa", "Sadaasa", "Muddee"},
		MonthsShort:   []string{"Ama", "Gur", "Bit", "Elb", "Cam", "Wax", "Ado", "Hag", "Fuu", "Onk", "Sad", "Mud"},
		Weekdays:      []string{"Dilbata", "Wiixata", "Qibxata", "Roobii", "Kamiisa", "Jimaata", "Sanbata"},
		WeekdaysShort: []string{"Dil", "Wii", "Qib", "Roo", "Kam", "Jim", "San"},
		AM:            "WD", PM: "WB", Midnight: "halkan walakkaa", Noon: "waaree",
	}
	locales["sn"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Ndira", "Kukadzi", "Kurume", "Kubvumbi", "Chivabvu", "Chikumi", "Chikunguru", "Nyamavhuvhu", "Gunyana", "Gumiguru", "Mbudzi", "Zvita"},
		MonthsShort:   []string{"Ndi", "Kuk", "Kur", "Kub", "Chi", "Chk", "Chg", "Nya", "Gun", "Gum", "Mbu", "Zvi"},
		Weekdays:      []string{"Svondo", "Muvhuro", "Chipiri", "Chitatu", "China", "Chishanu", "Mugovera"},
		WeekdaysShort: []string{"Svo", "Muv", "Chip", "Chit", "Chin", "Chis", "Mug"},
		AM:            "AM", PM: "PM", Midnight: "pakati peusiku", Noon: "masikati",
	}
	locales["lg"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Janwali", "Febwali", "Marisi", "Apuli", "Maayi", "Juuni", "Julaayi", "Agusito", "Sebuttemba", "Okitobba", "Novemba", "Desemba"},
		MonthsShort:   []string{"Jan", "Feb", "Mar", "Apu", "Maa", "Jun", "Jul", "Agu", "Seb", "Oki", "Nov", "Des"},
		Weekdays:      []string{"Sabiiti", "Balaza", "Lwakubiri", "Lwakusatu", "Lwakuna", "Lwakutaano", "Lwamukaaga"},
		WeekdaysShort: []string{"Sab", "Bal", "Lw2", "Lw3", "Lw4", "Lw5", "Lw6"},
		AM:            "AM", PM: "PM", Midnight: "ekiro", Noon: "ttuntu",
	}
	locales["ak"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Sanda-Ɔpɛpɔn", "Kwakwar-Ɔgyefuo", "Ɔbɛnem", "Oforisuo", "Kɔtɔnimma", "Ayɛwohomumu", "Kutawonsa", "Ɔsanaa", "Ɛbɔ", "Ahinime", "Obubuo", "Ɔpɛnimma"},
		MonthsShort:   []string{"S-Ɔ", "K-Ɔ", "Ɔbɛ", "Ofo", "Kɔt", "Ayɛ", "Kut", "Ɔsa", "Ɛbɔ", "Ahi", "Obu", "Ɔpɛ"},
		Weekdays:      []string{"Kwesida", "Dwowda", "Benada", "Wukuda", "Yawda", "Fida", "Memeneda"},
		WeekdaysShort: []string{"Kwe", "Dwo", "Ben", "Wuk", "Yaw", "Fia", "Mem"},
		AM:            "AN", PM: "EW", Midnight: "anadwo", Noon: "ewiaberɛ",
	}
	locales["ee"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Dzove", "Dzodze", "Tedoxe", "Afɔfĩe", "Dama", "Masatɔ", "Siamlɔm", "Deasiamime", "Anyɔnyɔ", "Kele", "Adeɛmekpɔxe", "Dzome"},
		MonthsShort:   []string{"Dzo", "Dzd", "Ted", "Afɔ", "Dam", "Mas", "Sia", "Dea", "Any", "Kel", "Ade", "Dzm"},
		Weekdays:      []string{"Kɔsiɖa", "Dzoɖa", "Blaɖa", "Kuɖa", "Yawoɖa", "Fiɖa", "Memleɖa"},
		WeekdaysShort: []string{"Kɔs", "Dzo", "Bla", "Kuɖ", "Yaw", "Fiɖ", "Mem"},
		AM:            "ŋdi", PM: "ɣetrɔ", Midnight: "zã", Noon: "ŋdɔ",
	}
}
