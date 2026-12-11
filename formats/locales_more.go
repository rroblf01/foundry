package formats

import "sort"

// SupportedLocales returns the locale identifiers with built-in format data.
func SupportedLocales() []string {
	out := make([]string, 0, len(locales))
	for locale := range locales {
		out = append(out, locale)
	}
	sort.Strings(out)
	return out
}

func init() {
	locales["it"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"},
		MonthsShort:   []string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"},
		Weekdays:      []string{"domenica", "lunedì", "martedì", "mercoledì", "giovedì", "venerdì", "sabato"},
		WeekdaysShort: []string{"dom", "lun", "mar", "mer", "gio", "ven", "sab"},
		AM:            "AM", PM: "PM", Midnight: "mezzanotte", Noon: "mezzogiorno",
	}
	locales["pt"] = Format{
		Date: `j \d\e F \d\e Y`, Time: "H:i", DateTime: `j \d\e F \d\e Y, H:i`,
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"},
		MonthsShort:   []string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"},
		Weekdays:      []string{"domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"},
		WeekdaysShort: []string{"dom", "seg", "ter", "qua", "qui", "sex", "sáb"},
		AM:            "AM", PM: "PM", Midnight: "meia-noite", Noon: "meio-dia",
	}
	locales["pt-br"] = locales["pt"]
	locales["nl"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d-m-Y", ShortDateTime: "d-m-Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"januari", "februari", "maart", "april", "mei", "juni", "juli", "augustus", "september", "oktober", "november", "december"},
		MonthsShort:   []string{"jan", "feb", "mrt", "apr", "mei", "jun", "jul", "aug", "sep", "okt", "nov", "dec"},
		Weekdays:      []string{"zondag", "maandag", "dinsdag", "woensdag", "donderdag", "vrijdag", "zaterdag"},
		WeekdaysShort: []string{"zo", "ma", "di", "wo", "do", "vr", "za"},
		AM:            "AM", PM: "PM", Midnight: "middernacht", Noon: "middag",
	}
	locales["sv"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "Y-m-d", ShortDateTime: "Y-m-d H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"januari", "februari", "mars", "april", "maj", "juni", "juli", "augusti", "september", "oktober", "november", "december"},
		MonthsShort:   []string{"jan", "feb", "mar", "apr", "maj", "jun", "jul", "aug", "sep", "okt", "nov", "dec"},
		Weekdays:      []string{"söndag", "måndag", "tisdag", "onsdag", "torsdag", "fredag", "lördag"},
		WeekdaysShort: []string{"sön", "mån", "tis", "ons", "tors", "fre", "lör"},
		AM:            "AM", PM: "PM", Midnight: "midnatt", Noon: "middag",
	}
	locales["pl"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"styczeń", "luty", "marzec", "kwiecień", "maj", "czerwiec", "lipiec", "sierpień", "wrzesień", "październik", "listopad", "grudzień"},
		MonthsShort:   []string{"sty", "lut", "mar", "kwi", "maj", "cze", "lip", "sie", "wrz", "paź", "lis", "gru"},
		Weekdays:      []string{"niedziela", "poniedziałek", "wtorek", "środa", "czwartek", "piątek", "sobota"},
		WeekdaysShort: []string{"niedz", "pon", "wt", "śr", "czw", "pt", "sob"},
		AM:            "AM", PM: "PM", Midnight: "północ", Noon: "południe",
	}
	locales["ru"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"},
		MonthsShort:   []string{"янв", "фев", "мар", "апр", "май", "июн", "июл", "авг", "сен", "окт", "ноя", "дек"},
		Weekdays:      []string{"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"},
		WeekdaysShort: []string{"вс", "пн", "вт", "ср", "чт", "пт", "сб"},
		AM:            "AM", PM: "PM", Midnight: "полночь", Noon: "полдень",
	}
	locales["ja"] = Format{
		Date: "Y年n月j日", Time: "H:i", DateTime: "Y年n月j日 H:i",
		ShortDate: "Y/m/d", ShortDateTime: "Y/m/d H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"},
		MonthsShort:   []string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"},
		Weekdays:      []string{"日曜日", "月曜日", "火曜日", "水曜日", "木曜日", "金曜日", "土曜日"},
		WeekdaysShort: []string{"日", "月", "火", "水", "木", "金", "土"},
		AM:            "午前", PM: "午後", Midnight: "真夜中", Noon: "正午",
	}
	locales["zh"] = Format{
		Date: "Y年n月j日", Time: "H:i", DateTime: "Y年n月j日 H:i",
		ShortDate: "Y/m/d", ShortDateTime: "Y/m/d H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"},
		MonthsShort:   []string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"},
		Weekdays:      []string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"},
		WeekdaysShort: []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"},
		AM:            "上午", PM: "下午", Midnight: "午夜", Noon: "中午",
	}
	locales["ar"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 6,
		Decimal: "٫", Thousand: "٬", NumberGrouping: 3,
		Months:        []string{"يناير", "فبراير", "مارس", "أبريل", "مايو", "يونيو", "يوليو", "أغسطس", "سبتمبر", "أكتوبر", "نوفمبر", "ديسمبر"},
		MonthsShort:   []string{"يناير", "فبراير", "مارس", "أبريل", "مايو", "يونيو", "يوليو", "أغسطس", "سبتمبر", "أكتوبر", "نوفمبر", "ديسمبر"},
		Weekdays:      []string{"الأحد", "الاثنين", "الثلاثاء", "الأربعاء", "الخميس", "الجمعة", "السبت"},
		WeekdaysShort: []string{"أحد", "اثنين", "ثلاثاء", "أربعاء", "خميس", "جمعة", "سبت"},
		AM:            "ص", PM: "م", Midnight: "منتصف الليل", Noon: "الظهر",
	}
	locales["tr"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"},
		MonthsShort:   []string{"Oca", "Şub", "Mar", "Nis", "May", "Haz", "Tem", "Ağu", "Eyl", "Eki", "Kas", "Ara"},
		Weekdays:      []string{"Pazar", "Pazartesi", "Salı", "Çarşamba", "Perşembe", "Cuma", "Cumartesi"},
		WeekdaysShort: []string{"Paz", "Pzt", "Sal", "Çar", "Per", "Cum", "Cmt"},
		AM:            "ÖÖ", PM: "ÖS", Midnight: "gece yarısı", Noon: "öğlen",
	}
	locales["hi"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"जनवरी", "फ़रवरी", "मार्च", "अप्रैल", "मई", "जून", "जुलाई", "अगस्त", "सितंबर", "अक्टूबर", "नवंबर", "दिसंबर"},
		MonthsShort:   []string{"जन", "फ़र", "मार्च", "अप्रैल", "मई", "जून", "जुल", "अग", "सित", "अक्टू", "नव", "दिस"},
		Weekdays:      []string{"रविवार", "सोमवार", "मंगलवार", "बुधवार", "गुरुवार", "शुक्रवार", "शनिवार"},
		WeekdaysShort: []string{"रवि", "सोम", "मंगल", "बुध", "गुरु", "शुक्र", "शनि"},
		AM:            "पूर्वाह्न", PM: "अपराह्न", Midnight: "मध्यरात्रि", Noon: "दोपहर",
	}
	locales["ko"] = Format{
		Date: "Y년 n월 j일", Time: "H:i", DateTime: "Y년 n월 j일 H:i",
		ShortDate: "Y. m. d.", ShortDateTime: "Y. m. d. H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"1월", "2월", "3월", "4월", "5월", "6월", "7월", "8월", "9월", "10월", "11월", "12월"},
		MonthsShort:   []string{"1월", "2월", "3월", "4월", "5월", "6월", "7월", "8월", "9월", "10월", "11월", "12월"},
		Weekdays:      []string{"일요일", "월요일", "화요일", "수요일", "목요일", "금요일", "토요일"},
		WeekdaysShort: []string{"일", "월", "화", "수", "목", "금", "토"},
		AM:            "오전", PM: "오후", Midnight: "자정", Noon: "정오",
	}
	locales["da"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"januar", "februar", "marts", "april", "maj", "juni", "juli", "august", "september", "oktober", "november", "december"},
		MonthsShort:   []string{"jan", "feb", "mar", "apr", "maj", "jun", "jul", "aug", "sep", "okt", "nov", "dec"},
		Weekdays:      []string{"søndag", "mandag", "tirsdag", "onsdag", "torsdag", "fredag", "lørdag"},
		WeekdaysShort: []string{"søn", "man", "tir", "ons", "tor", "fre", "lør"},
		AM:            "AM", PM: "PM", Midnight: "midnat", Noon: "middag",
	}
	locales["fi"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"tammikuu", "helmikuu", "maaliskuu", "huhtikuu", "toukokuu", "kesäkuu", "heinäkuu", "elokuu", "syyskuu", "lokakuu", "marraskuu", "joulukuu"},
		MonthsShort:   []string{"tammi", "helmi", "maalis", "huhti", "touko", "kesä", "heinä", "elo", "syys", "loka", "marras", "joulu"},
		Weekdays:      []string{"sunnuntai", "maanantai", "tiistai", "keskiviikko", "torstai", "perjantai", "lauantai"},
		WeekdaysShort: []string{"su", "ma", "ti", "ke", "to", "pe", "la"},
		AM:            "AM", PM: "PM", Midnight: "keskiyö", Noon: "keskipäivä",
	}
	locales["cs"] = Format{
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"leden", "únor", "březen", "duben", "květen", "červen", "červenec", "srpen", "září", "říjen", "listopad", "prosinec"},
		MonthsShort:   []string{"led", "úno", "bře", "dub", "kvě", "čvn", "čvc", "srp", "zář", "říj", "lis", "pro"},
		Weekdays:      []string{"neděle", "pondělí", "úterý", "středa", "čtvrtek", "pátek", "sobota"},
		WeekdaysShort: []string{"ne", "po", "út", "st", "čt", "pá", "so"},
		AM:            "AM", PM: "PM", Midnight: "půlnoc", Noon: "poledne",
	}
	locales["ro"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"ianuarie", "februarie", "martie", "aprilie", "mai", "iunie", "iulie", "august", "septembrie", "octombrie", "noiembrie", "decembrie"},
		MonthsShort:   []string{"ian", "feb", "mar", "apr", "mai", "iun", "iul", "aug", "sep", "oct", "nov", "dec"},
		Weekdays:      []string{"duminică", "luni", "marți", "miercuri", "joi", "vineri", "sâmbătă"},
		WeekdaysShort: []string{"dum", "lun", "mar", "mie", "joi", "vin", "sâm"},
		AM:            "AM", PM: "PM", Midnight: "miezul nopții", Noon: "amiază",
	}
	locales["el"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"Ιανουαρίου", "Φεβρουαρίου", "Μαρτίου", "Απριλίου", "Μαΐου", "Ιουνίου", "Ιουλίου", "Αυγούστου", "Σεπτεμβρίου", "Οκτωβρίου", "Νοεμβρίου", "Δεκεμβρίου"},
		MonthsShort:   []string{"Ιαν", "Φεβ", "Μαρ", "Απρ", "Μαΐ", "Ιουν", "Ιουλ", "Αυγ", "Σεπ", "Οκτ", "Νοε", "Δεκ"},
		Weekdays:      []string{"Κυριακή", "Δευτέρα", "Τρίτη", "Τετάρτη", "Πέμπτη", "Παρασκευή", "Σάββατο"},
		WeekdaysShort: []string{"Κυρ", "Δευ", "Τρί", "Τετ", "Πέμ", "Παρ", "Σάβ"},
		AM:            "π.μ.", PM: "μ.μ.", Midnight: "μεσάνυχτα", Noon: "μεσημέρι",
	}
	locales["he"] = Format{
		Date: "j בF Y", Time: "H:i", DateTime: "j בF Y, H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"ינואר", "פברואר", "מרץ", "אפריל", "מאי", "יוני", "יולי", "אוגוסט", "ספטמבר", "אוקטובר", "נובמבר", "דצמבר"},
		MonthsShort:   []string{"ינו׳", "פבר׳", "מרץ", "אפר׳", "מאי", "יוני", "יולי", "אוג׳", "ספט׳", "אוק׳", "נוב׳", "דצמ׳"},
		Weekdays:      []string{"ראשון", "שני", "שלישי", "רביעי", "חמישי", "שישי", "שבת"},
		WeekdaysShort: []string{"א׳", "ב׳", "ג׳", "ד׳", "ה׳", "ו׳", "ש׳"},
		AM:            "לפנה״צ", PM: "אחה״צ", Midnight: "חצות", Noon: "צהריים",
	}
	locales["id"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"},
		MonthsShort:   []string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"},
		Weekdays:      []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"},
		WeekdaysShort: []string{"Min", "Sen", "Sel", "Rab", "Kam", "Jum", "Sab"},
		AM:            "AM", PM: "PM", Midnight: "tengah malam", Noon: "tengah hari",
	}
	locales["vi"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"tháng 1", "tháng 2", "tháng 3", "tháng 4", "tháng 5", "tháng 6", "tháng 7", "tháng 8", "tháng 9", "tháng 10", "tháng 11", "tháng 12"},
		MonthsShort:   []string{"thg 1", "thg 2", "thg 3", "thg 4", "thg 5", "thg 6", "thg 7", "thg 8", "thg 9", "thg 10", "thg 11", "thg 12"},
		Weekdays:      []string{"Chủ Nhật", "Thứ Hai", "Thứ Ba", "Thứ Tư", "Thứ Năm", "Thứ Sáu", "Thứ Bảy"},
		WeekdaysShort: []string{"CN", "T2", "T3", "T4", "T5", "T6", "T7"},
		AM:            "SA", PM: "CH", Midnight: "nửa đêm", Noon: "trưa",
	}
	locales["th"] = Format{
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"มกราคม", "กุมภาพันธ์", "มีนาคม", "เมษายน", "พฤษภาคม", "มิถุนายน", "กรกฎาคม", "สิงหาคม", "กันยายน", "ตุลาคม", "พฤศจิกายน", "ธันวาคม"},
		MonthsShort:   []string{"ม.ค.", "ก.พ.", "มี.ค.", "เม.ย.", "พ.ค.", "มิ.ย.", "ก.ค.", "ส.ค.", "ก.ย.", "ต.ค.", "พ.ย.", "ธ.ค."},
		Weekdays:      []string{"อาทิตย์", "จันทร์", "อังคาร", "พุธ", "พฤหัสบดี", "ศุกร์", "เสาร์"},
		WeekdaysShort: []string{"อา.", "จ.", "อ.", "พ.", "พฤ.", "ศ.", "ส."},
		AM:            "ก่อนเที่ยง", PM: "หลังเที่ยง", Midnight: "เที่ยงคืน", Noon: "เที่ยง",
	}
}
