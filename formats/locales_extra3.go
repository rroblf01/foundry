package formats

func init() {
	locales["ps"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 6,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"جنوري", "فبروري", "مارچ", "اپریل", "مۍ", "جون", "جولای", "اګست", "سپتمبر", "اکتوبر", "نومبر", "دسمبر"},
		MonthsShort:   []string{"جن", "فبر", "مار", "اپر", "مۍ", "جون", "جول", "اګ", "سپ", "اکت", "نوم", "دس"},
		Weekdays:      []string{"یکشنبه", "دوشنبه", "سه‌شنبه", "چهارشنبه", "پنجشنبه", "جمعه", "شنبه"},
		WeekdaysShort: []string{"یک", "دو", "سه", "چهار", "پنج", "جمعه", "شنبه"},
		AM:            "AM", PM: "PM", Midnight: "نیمه‌شپه", Noon: "غرمه",
	}
	locales["sd"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"جنوري", "فيبروري", "مارچ", "اپريل", "مئي", "جون", "جولاءِ", "آگسٽ", "سيپٽمبر", "آڪٽوبر", "نومبر", "ڊسمبر"},
		MonthsShort:   []string{"جن", "فيب", "مار", "اپر", "مئي", "جون", "جول", "آگ", "سيپ", "آڪٽ", "نوم", "ڊس"},
		Weekdays:      []string{"آچر", "سومر", "اڱارو", "اربع", "خميس", "جمع", "ڇنڇر"},
		WeekdaysShort: []string{"آچر", "سومر", "اڱار", "اربع", "خميس", "جمع", "ڇنڇ"},
		AM:            "AM", PM: "PM", Midnight: "اڌ رات", Noon: "منجهند",
	}
	locales["ckb"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/M/Y", ShortDateTime: "d/M/Y H:i", FirstDayOfWeek: 6,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"کانوونی دووەم", "شوبات", "ئازار", "نیسان", "ئایار", "حوزەیران", "تەممووز", "ئاب", "ئەیلوول", "تشرینی یەکەم", "تشرینی دووەم", "کانوونی یەکەم"},
		MonthsShort:   []string{"کان", "شوب", "ئاز", "نیس", "ئای", "حوز", "تەم", "ئاب", "ئەیل", "تشر١", "تشر٢", "کان٢"},
		Weekdays:      []string{"یەکشەممە", "دووشەممە", "سێشەممە", "چوارشەممە", "پێنجشەممە", "هەینی", "شەممە"},
		WeekdaysShort: []string{"یەک", "دوو", "سێ", "چوار", "پێنج", "هەینی", "شەم"},
		AM:            "AM", PM: "PM", Midnight: "نیوەشەو", Noon: "نیوەڕۆ",
	}
}
