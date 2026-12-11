package formats

func init() {
	locales["so"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Janaayo", "Febraayo", "Maarso", "Abriil", "Maajo", "Juun", "Luulyo", "Agoosto", "Sebtembar", "Oktoobar", "Nofembar", "Desembar"},
		MonthsShort:   []string{"Jan", "Feb", "Mar", "Abr", "May", "Jun", "Lul", "Ago", "Seb", "Okt", "Nof", "Des"},
		Weekdays:      []string{"Axdiga", "Isniinta", "Talaadada", "Arbacada", "Khamiista", "Jimcaha", "Sabtida"},
		WeekdaysShort: []string{"Axd", "Isn", "Tal", "Arb", "Kha", "Jim", "Sab"},
		AM:            "GH", PM: "GD", Midnight: "habeenbadh", Noon: "duhurnimo",
	}
	locales["yo"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Ṣẹ́rẹ́", "Èrèlè", "Ẹrẹ̀nà", "Ìgbé", "Ẹ̀bibi", "Òkúdu", "Agẹmọ", "Ògún", "Owewe", "Ọ̀wàrà", "Bélú", "Ọ̀pẹ̀"},
		MonthsShort:   []string{"Ṣẹ́r", "Èrè", "Ẹrẹ̀", "Ìgb", "Ẹ̀b", "Òkú", "Agẹ", "Ògú", "Owe", "Ọ̀wà", "Bél", "Ọ̀pẹ̀"},
		Weekdays:      []string{"Ọjọ́ Àìkú", "Ọjọ́ Ajé", "Ọjọ́ Ìsẹ́gun", "Ọjọ́rú", "Ọjọ́bọ", "Ọjọ́ Ẹtì", "Ọjọ́ Àbámẹ́ta"},
		WeekdaysShort: []string{"Àìkú", "Ajé", "Ìsẹ́gun", "Ọjọ́rú", "Ọjọ́bọ", "Ẹtì", "Àbámẹ́ta"},
		AM:            "Àárọ̀", PM: "Ọ̀sán", Midnight: "ọ̀gànjọ́", Noon: "ọ̀sán",
	}
	locales["ig"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Jenụwarị", "Febrụwarị", "Maachị", "Epreel", "Mee", "Juun", "Julaị", "Ọgọọst", "Septemba", "Ọktoba", "Novemba", "Disemba"},
		MonthsShort:   []string{"Jen", "Feb", "Maa", "Epr", "Mee", "Jun", "Jul", "Ọgọ", "Sep", "Ọkt", "Nov", "Dis"},
		Weekdays:      []string{"Sọnde", "Mọnde", "Tuzde", "Wenezde", "Tọọzde", "Fraịde", "Satọde"},
		WeekdaysShort: []string{"Sọn", "Mọn", "Tuz", "Wen", "Tọọ", "Fra", "Sat"},
		AM:            "A.M.", PM: "P.M.", Midnight: "etiti abalị", Noon: "ehihie",
	}
	locales["ha"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Janairu", "Faburairu", "Maris", "Afirilu", "Mayu", "Yuni", "Yuli", "Agusta", "Satumba", "Oktoba", "Nuwamba", "Disamba"},
		MonthsShort:   []string{"Jan", "Fab", "Mar", "Afi", "May", "Yun", "Yul", "Agu", "Sat", "Okt", "Nuw", "Dis"},
		Weekdays:      []string{"Lahadi", "Litinin", "Talata", "Laraba", "Alhamis", "Juma'a", "Asabar"},
		WeekdaysShort: []string{"Lah", "Lit", "Tal", "Lar", "Alh", "Jum", "Asa"},
		AM:            "AM", PM: "PM", Midnight: "tsakar dare", Noon: "tsakar rana",
	}
	locales["zu"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Januwari", "Februwari", "Mashi", "Ephreli", "Meyi", "Juni", "Julayi", "Agasti", "Septhemba", "Okthoba", "Novemba", "Disemba"},
		MonthsShort:   []string{"Jan", "Feb", "Mas", "Eph", "Mey", "Jun", "Jul", "Aga", "Sep", "Okt", "Nov", "Dis"},
		Weekdays:      []string{"Sonto", "Msombuluko", "Lwesibili", "Lwesithathu", "Lwesine", "Lwesihlanu", "Mgqibelo"},
		WeekdaysShort: []string{"Son", "Mso", "Bil", "Tha", "Sin", "Hla", "Mgq"},
		AM:            "AM", PM: "PM", Midnight: "phakathi kwamabili", Noon: "emini",
	}
	locales["xh"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Janyuwari", "Februwari", "Matshi", "Epreli", "Meyi", "Juni", "Julayi", "Agasti", "Septemba", "Oktobha", "Novemba", "Disemba"},
		MonthsShort:   []string{"Jan", "Feb", "Mat", "Epr", "Mey", "Jun", "Jul", "Aga", "Sep", "Okt", "Nov", "Dis"},
		Weekdays:      []string{"Cawe", "Mvulo", "Lwesibini", "Lwesithathu", "Lwesine", "Lwesihlanu", "Mgqibelo"},
		WeekdaysShort: []string{"Caw", "Mvu", "Bin", "Tha", "Sin", "Hla", "Mgq"},
		AM:            "AM", PM: "PM", Midnight: "ezinzulwini zobusuku", Noon: "emini",
	}
	locales["st"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Pherekhong", "Hlakola", "Tlhakubele", "Mmesa", "Motsheanong", "Phupjane", "Phupu", "Phato", "Lwetse", "Mphalane", "Pundungwane", "Tshitwe"},
		MonthsShort:   []string{"Phe", "Hla", "Tlh", "Mme", "Mot", "Phu", "Php", "Pha", "Lwe", "Mph", "Pun", "Tsh"},
		Weekdays:      []string{"Sontaha", "Mantaha", "Labobedi", "Laboraro", "Labone", "Labohlano", "Moqebelo"},
		WeekdaysShort: []string{"Son", "Man", "Bed", "Rar", "One", "Hla", "Moq"},
		AM:            "AM", PM: "PM", Midnight: "har'a mpa ea bosiu", Noon: "motšehare",
	}
	locales["tn"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Ferikgong", "Tlhakole", "Mopitlwe", "Moranang", "Motsheganong", "Seetebosigo", "Phukwi", "Phatwe", "Lwetse", "Diphalane", "Ngwanatsele", "Sedimonthole"},
		MonthsShort:   []string{"Fer", "Tlh", "Mop", "Mor", "Mot", "See", "Phu", "Pha", "Lwe", "Dip", "Ngw", "Sed"},
		Weekdays:      []string{"Sontaga", "Mosupologo", "Labobedi", "Laboraro", "Labone", "Labotlhano", "Matlhatso"},
		WeekdaysShort: []string{"Son", "Mos", "Bed", "Rar", "One", "Bot", "Mat"},
		AM:            "AM", PM: "PM", Midnight: "bosiu", Noon: "motshegare",
	}
	locales["ny"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Januwale", "Febuluwale", "Malichi", "Epulo", "Mei", "Juni", "Julayi", "Ogasiti", "Seputembala", "Okutobala", "Novembala", "Disembala"},
		MonthsShort:   []string{"Jan", "Feb", "Mal", "Epu", "Mei", "Jun", "Jul", "Oga", "Sep", "Oku", "Nov", "Dis"},
		Weekdays:      []string{"Lamlungu", "Lolemba", "Lachiwiri", "Lachitatu", "Lachinayi", "Lachisanu", "Loweruka"},
		WeekdaysShort: []string{"Lam", "Lol", "Wir", "Tat", "Nay", "San", "Wer"},
		AM:            "AM", PM: "PM", Midnight: "pakati pausiku", Noon: "masana",
	}
	locales["rw"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Mutarama", "Gashyantare", "Werurwe", "Mata", "Gicurasi", "Kamena", "Nyakanga", "Kanama", "Nzeli", "Ukwakira", "Ugushyingo", "Ukuboza"},
		MonthsShort:   []string{"Mut", "Gas", "Wer", "Mat", "Gic", "Kam", "Nya", "Kan", "Nze", "Ukw", "Ugu", "Uku"},
		Weekdays:      []string{"Ku cyumweru", "Kuwa mbere", "Kuwa kabiri", "Kuwa gatatu", "Kuwa kane", "Kuwa gatanu", "Kuwa gatandatu"},
		WeekdaysShort: []string{"Cyu", "Mbe", "Kab", "Gat", "Kan", "Gat", "Gat"},
		AM:            "AM", PM: "PM", Midnight: "ijoro", Noon: "saa sita",
	}
}
