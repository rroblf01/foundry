package formats

func init() {
	locales["su"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 0,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"Januari", "Pébruari", "Maret", "April", "Méi", "Juni", "Juli", "Agustus", "Séptémber", "Oktober", "Nopémber", "Désémber"},
		MonthsShort:   []string{"Jan", "Péb", "Mar", "Apr", "Méi", "Jun", "Jul", "Agu", "Sép", "Okt", "Nop", "Dés"},
		Weekdays:      []string{"Minggu", "Senén", "Salasa", "Rebo", "Kemis", "Jumaah", "Saptu"},
		WeekdaysShort: []string{"Ming", "Sen", "Sal", "Reb", "Kem", "Jum", "Sap"},
		AM:            "AM", PM: "PM", Midnight: "tengah peuting", Noon: "beurang",
	}
	locales["jv"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 0,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"},
		MonthsShort:   []string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"},
		Weekdays:      []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"},
		WeekdaysShort: []string{"Min", "Sen", "Sel", "Rab", "Kam", "Jum", "Sab"},
		AM:            "AM", PM: "PM", Midnight: "tengah wengi", Noon: "awan",
	}
	locales["ceb"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "m/d/Y", ShortDateTime: "m/d/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Enero", "Pebrero", "Marso", "Abril", "Mayo", "Hunyo", "Hulyo", "Agosto", "Septiyembre", "Oktubre", "Nobyembre", "Disyembre"},
		MonthsShort:   []string{"Ene", "Peb", "Mar", "Abr", "May", "Hun", "Hul", "Ago", "Sep", "Okt", "Nob", "Dis"},
		Weekdays:      []string{"Domingo", "Lunes", "Martes", "Miyerkules", "Huwebes", "Biyernes", "Sabado"},
		WeekdaysShort: []string{"Dom", "Lun", "Mar", "Miy", "Huw", "Biy", "Sab"},
		AM:            "AM", PM: "PM", Midnight: "tungang gabii", Noon: "udto",
	}
	locales["haw"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "m/d/Y", ShortDateTime: "m/d/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"Ianuali", "Pepeluali", "Malaki", "ʻApelila", "Mei", "Iune", "Iulai", "ʻAukake", "Kepakemapa", "ʻOkakopa", "Nowemapa", "Kekemapa"},
		MonthsShort:   []string{"Ian", "Pep", "Mal", "ʻAp", "Mei", "Iun", "Iul", "ʻAu", "Kep", "ʻOk", "Now", "Kek"},
		Weekdays:      []string{"Lāpule", "Poʻakahi", "Poʻalua", "Poʻakolu", "Poʻahā", "Poʻalima", "Poʻaono"},
		WeekdaysShort: []string{"Lāp", "P1", "P2", "P3", "P4", "P5", "P6"},
		AM:            "AM", PM: "PM", Midnight: "aumoe", Noon: "awakea",
	}
}
