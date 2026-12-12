package formats

func init() {
	locales["mg"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Janoary", "Febroary", "Martsa", "Aprily", "Mey", "Jona", "Jolay", "Aogositra", "Septambra", "Oktobra", "Novambra", "Desambra"},
		MonthsShort:   []string{"Jan", "Feb", "Mar", "Apr", "Mey", "Jon", "Jol", "Aog", "Sep", "Okt", "Nov", "Des"},
		Weekdays:      []string{"Alahady", "Alatsinainy", "Talata", "Alarobia", "Alakamisy", "Zoma", "Asabotsy"},
		WeekdaysShort: []string{"Alah", "Alat", "Tal", "Alar", "Alak", "Zom", "Asa"},
		AM:            "AM", PM: "PM", Midnight: "misasakalina", Noon: "mitataovovonana",
	}
	locales["mi"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Kohitātea", "Rāwhia", "Maehe", "Āperira", "Mei", "Hune", "Hūrae", "Ākuhata", "Hepetema", "Oketopa", "Noema", "Tīhema"},
		MonthsShort:   []string{"Kohi", "Rāwh", "Mae", "Āpe", "Mei", "Hun", "Hūr", "Āku", "Hep", "Oke", "Noe", "Tīh"},
		Weekdays:      []string{"Rātapu", "Rāhina", "Rātū", "Rāapa", "Rāpare", "Rāmere", "Rāhoroi"},
		WeekdaysShort: []string{"Tapu", "Hina", "Tū", "Apa", "Pare", "Mere", "Horoi"},
		AM:            "AM", PM: "PM", Midnight: "waenganui pō", Noon: "poutūmārō",
	}
	locales["sm"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Ianuari", "Fepuari", "Mati", "Aperila", "Me", "Iuni", "Iulai", "Aokuso", "Setema", "Oketopa", "Novema", "Tesema"},
		MonthsShort:   []string{"Ian", "Fep", "Mat", "Ape", "Me", "Iun", "Iul", "Aok", "Set", "Oke", "Nov", "Tes"},
		Weekdays:      []string{"Aso Sa", "Aso Gafua", "Aso Lua", "Aso Lulu", "Aso Tofi", "Aso Faraile", "Aso To'ona'i"},
		WeekdaysShort: []string{"Sa", "Gafua", "Lua", "Lulu", "Tofi", "Faraile", "To'ona'i"},
		AM:            "AM", PM: "PM", Midnight: "vaeluapo", Noon: "aō",
	}
	locales["to"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Sānuali", "Fēpueli", "Maʻasi", "ʻEpeleli", "Mē", "Sune", "Siulai", "ʻAokosi", "Sepitema", "ʻOkatopa", "Nōvema", "Tīsema"},
		MonthsShort:   []string{"Sān", "Fēp", "Maʻa", "ʻEpe", "Mē", "Sun", "Siu", "ʻAok", "Sep", "ʻOka", "Nōv", "Tīs"},
		Weekdays:      []string{"Sāpate", "Mōnite", "Tūsite", "Pulelulu", "Tuʻapulelulu", "Falaite", "Tokonaki"},
		WeekdaysShort: []string{"Sāp", "Mōn", "Tūs", "Pul", "Tuʻa", "Fal", "Tok"},
		AM:            "AM", PM: "PM", Midnight: "tuʻu apogipogi", Noon: "hoʻatā",
	}
}
