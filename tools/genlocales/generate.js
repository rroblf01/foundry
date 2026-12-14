#!/usr/bin/env node
'use strict';

// Generates formats/zz_locales_cldr.go for every CLDR locale that is not
// already curated by hand in formats/*.go. Run from the repository root:
//
//   cd tools/genlocales && npm ci && npm run generate
//
// The generated file is committed; CI does not need Node for the Go build.

const fs = require('fs');
const path = require('path');

const root = path.resolve(__dirname, '..', '..');
const formatsDir = path.join(root, 'formats');
const output = path.join(formatsDir, 'zz_locales_cldr.go');
const currencyOutput = path.join(formatsDir, 'zz_locales_currency_cldr.go');
const numberOutput = path.join(formatsDir, 'zz_locales_numbers_cldr.go');

const cldrCore = path.join(__dirname, 'node_modules', 'cldr-core');
const cldrDates = path.join(__dirname, 'node_modules', 'cldr-dates-full');
const cldrNumbers = path.join(__dirname, 'node_modules', 'cldr-numbers-full');

const available = JSON.parse(
  fs.readFileSync(path.join(cldrCore, 'availableLocales.json'), 'utf8'),
).availableLocales.full;
const weekData = JSON.parse(
  fs.readFileSync(path.join(cldrCore, 'supplemental', 'weekData.json'), 'utf8'),
).supplemental.weekData.firstDay;
const likelySubtags = JSON.parse(
  fs.readFileSync(path.join(cldrCore, 'supplemental', 'likelySubtags.json'), 'utf8'),
).supplemental.likelySubtags;
const currencyData = JSON.parse(
  fs.readFileSync(path.join(cldrCore, 'supplemental', 'currencyData.json'), 'utf8'),
).supplemental.currencyData.region;
const numberingSystems = JSON.parse(
  fs.readFileSync(path.join(cldrCore, 'supplemental', 'numberingSystems.json'), 'utf8'),
).supplemental.numberingSystems;

function curatedLocales() {
  const keys = new Set();
  for (const name of fs.readdirSync(formatsDir)) {
    if (!name.endsWith('.go') || name.startsWith('zz_locales_') || name.endsWith('_test.go')) {
      continue;
    }
    const source = fs.readFileSync(path.join(formatsDir, name), 'utf8');
    for (const match of source.matchAll(/locales\["([^"]+)"\]/g)) {
      keys.add(match[1].toLowerCase());
    }
    if (name === 'formats.go') {
      for (const match of source.matchAll(/"([^"]+)":\s*\{/g)) {
        keys.add(match[1].toLowerCase());
      }
    }
  }
  return keys;
}

const DJANGO_TOKENS = new Set(
  'YymnFMbEdjlwNSWztLHGhgisu aAPeOTZUcr'.replace(/ /g, '').split(''),
);

function escapeLiteral(text) {
  let out = '';
  for (const rune of text) {
    out += '\\' + rune;
  }
  return out;
}

function mapToken(token, count, kind) {
  switch (token) {
    case 'G':
      return '';
    case 'y':
    case 'Y':
    case 'u':
      return count === 2 ? 'y' : 'Y';
    case 'M':
    case 'L':
      if (kind === 'date-short') {
        return count >= 2 ? 'm' : 'n';
      }
      if (count >= 4) {
        return 'F';
      }
      if (count === 3) {
        return 'M';
      }
      return 'n';
    case 'd':
      return count >= 2 ? 'd' : 'j';
    case 'E':
    case 'e':
    case 'c':
      return count >= 4 ? 'l' : 'D';
    case 'a':
    case 'b':
    case 'B':
      return 'a';
    case 'H':
    case 'k':
      return count >= 2 ? 'H' : 'G';
    case 'h':
    case 'K':
      return count >= 2 ? 'h' : 'g';
    case 'm':
      return 'i';
    case 's':
      return 's';
    case 'S':
    case 'Q':
    case 'q':
    case 'w':
    case 'W':
    case 'D':
    case 'F':
    case 'g':
    case 'z':
    case 'Z':
    case 'O':
    case 'v':
    case 'V':
    case 'X':
    case 'x':
      return '';
    default:
      return '';
  }
}

function convertPattern(pattern, kind) {
  pattern = pattern.replace(/\s+/g, ' ').trim();
  let out = '';
  for (let i = 0; i < pattern.length; ) {
    const rune = pattern[i];
    if (rune === "'") {
      let literal = '';
      i += 1;
      while (i < pattern.length) {
        if (pattern[i] === "'") {
          if (pattern[i + 1] === "'") {
            literal += "'";
            i += 2;
            continue;
          }
          i += 1;
          break;
        }
        literal += pattern[i];
        i += 1;
      }
      out += escapeLiteral(literal);
      continue;
    }
    if (/[A-Za-z]/.test(rune)) {
      let end = i;
      while (end < pattern.length && pattern[end] === rune) {
        end += 1;
      }
      out += mapToken(rune, end - i, kind);
      i = end;
      continue;
    }
    out += escapeLiteral(rune);
    i += 1;
  }
  return out;
}

function joinDateTime(datePattern, timePattern, separator) {
  if (!separator) {
    separator = '{1}, {0}';
  }
  let out = '';
  for (let i = 0; i < separator.length; ) {
    if (separator.startsWith('{1}', i)) {
      out += datePattern;
      i += 3;
      continue;
    }
    if (separator.startsWith('{0}', i)) {
      out += timePattern;
      i += 3;
      continue;
    }
    out += escapeLiteral(separator[i]);
    i += 1;
  }
  return out;
}

function pickDayPeriod(periods, key) {
  for (const width of ['wide', 'abbreviated', 'narrow']) {
    const value = periods && periods[width] && periods[width][key];
    if (value) {
      return value;
    }
  }
  return '';
}

function defaultCurrency(region) {
  const entries = currencyData[region] || currencyData['001'] || [];
  let best = null;
  for (const entry of entries) {
    for (const [code, meta] of Object.entries(entry)) {
      if (meta._to) {
        continue;
      }
      const from = meta._from || '';
      if (!best || from >= best.from) {
        best = { code, from };
      }
    }
  }
  return best ? best.code : 'USD';
}

function regionFor(locale) {
  const parts = locale.split('-');
  for (let i = parts.length - 1; i >= 1; i -= 1) {
    if (/^[A-Z]{2}$/.test(parts[i]) || /^[0-9]{3}$/.test(parts[i])) {
      return parts[i];
    }
  }
  const likely = likelySubtags[locale] || likelySubtags[parts[0]] || likelySubtags.und || '';
  const likelyParts = likely.split('-');
  const last = likelyParts[likelyParts.length - 1];
  if (/^[A-Z]{2}$/.test(last) || /^[0-9]{3}$/.test(last)) {
    return last;
  }
  return '001';
}

const WEEKDAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat'];
const WEEKDAY_INDEX = { sun: 0, mon: 1, tue: 2, wed: 3, thu: 4, fri: 5, sat: 6 };

function loadJSON(file) {
  try {
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch (error) {
    return null;
  }
}

function compactSuffix(pattern) {
  let last = -1;
  for (let i = 0; i < pattern.length; i += 1) {
    if (pattern[i] === '0') {
      last = i;
    }
  }
  if (last < 0) {
    return '';
  }
  let raw = pattern.slice(last + 1);
  let out = '';
  let quoted = false;
  for (let i = 0; i < raw.length; i += 1) {
    const ch = raw[i];
    if (ch === "'") {
      if (quoted && raw[i + 1] === "'") {
        out += "'";
        i += 1;
        continue;
      }
      quoted = !quoted;
      continue;
    }
    out += ch;
  }
  return out;
}

function numberExtras(locale, numbers) {
  let system = 'latn';
  let symbols = null;
  if (numbers) {
    system = numbers.defaultNumberingSystem || 'latn';
    symbols = numbers[`symbols-numberSystem-${system}`] || numbers['symbols-numberSystem-latn'];
  }
  const numbering = numberingSystems[system] || numberingSystems.latn;
  const digits = numbering && numbering._digits ? numbering._digits : '0123456789';
  let exponential = (symbols && symbols.exponential) || 'E';
  let percentSymbol = (symbols && symbols.percentSign) || '%';
  let percentBefore = false;
  let percentSpace = false;
  let percentDecimals = 0;
  if (numbers) {
    const pattern = numbers[`percentFormats-numberSystem-${system}`]?.standard || '';
    if (pattern) {
      const symbolIndex = pattern.indexOf('%');
      const zeroIndex = pattern.search(/[0#]/);
      percentBefore = symbolIndex >= 0 && zeroIndex >= 0 && symbolIndex < zeroIndex;
      if (symbolIndex >= 0 && zeroIndex >= 0) {
        const between = percentBefore
          ? pattern.slice(symbolIndex + 1, zeroIndex)
          : pattern.slice(zeroIndex, symbolIndex);
        percentSpace = /\s/.test(between);
      }
      const decimal = pattern.match(/\.(0+)/);
      percentDecimals = decimal ? decimal[1].length : 0;
    }
  }
  const compact = {};
  if (numbers) {
    const short = numbers[`decimalFormats-numberSystem-${system}`]?.short?.decimalFormat || {};
    for (const [key, pattern] of Object.entries(short)) {
      if (!key.endsWith('-count-other')) {
        continue;
      }
      const scale = parseInt(key, 10);
      if (scale > 0 && scale <= 1000000000000000000 && pattern) {
        compact[scale] = pattern;
      }
    }
  }
  return {
    Digits: digits,
    Exponential: exponential,
    PercentSymbol: percentSymbol,
    PercentBefore: percentBefore,
    PercentSpace: percentSpace,
    PercentDecimals: percentDecimals,
    Compact: compact,
  };
}

function renderNumberExtras(locale, extras) {
  const lines = [];
  lines.push(`\tif format, ok := locales[${goString(locale)}]; ok {`);
  lines.push(`\t\tif format.Digits == "" { format.Digits = ${goString(extras.Digits)} }`);
  lines.push(`\t\tif format.Exponential == "" { format.Exponential = ${goString(extras.Exponential)} }`);
  lines.push(`\t\tif format.PercentSymbol == "" { format.PercentSymbol = ${goString(extras.PercentSymbol)} }`);
  lines.push(`\t\tif format.PercentDecimals == 0 { format.PercentDecimals = ${extras.PercentDecimals} }`);
  if (extras.PercentBefore) {
    lines.push(`\t\tformat.PercentBefore = true`);
  }
  if (extras.PercentSpace) {
    lines.push(`\t\tformat.PercentSpace = true`);
  }
  if (extras.Compact && Object.keys(extras.Compact).length > 0) {
    lines.push(`\t\tif len(format.Compact) == 0 {`);
    const entries = Object.entries(extras.Compact)
      .map(([scale, suffix]) => `${scale}: ${goString(suffix)}`)
      .sort((a, b) => parseInt(a, 10) - parseInt(b, 10));
    lines.push(`\t\t\tformat.Compact = map[int64]string{${entries.join(', ')}}`);
    lines.push(`\t\t}`);
  }
  lines.push(`\t\tlocales[${goString(locale)}] = format`);
  lines.push(`\t}`);
  return lines.join('\n');
}

function currencyFor(locale, numbers) {
  const region = regionFor(locale);
  let currencyCode = defaultCurrency(region);
  let currencySymbol = currencyCode;
  let currencyBefore = true;
  let currencyDecimals = 2;
  const currencyDoc = loadJSON(path.join(cldrNumbers, 'main', locale, 'currencies.json'));
  if (currencyDoc && currencyDoc.main && currencyDoc.main[locale]) {
    const currencies = currencyDoc.main[locale].numbers.currencies;
    const info = currencies && currencies[currencyCode];
    if (info && info.symbol) {
      currencySymbol = info.symbol;
    }
  }
  if (numbers) {
    const system = numbers.defaultNumberingSystem || 'latn';
    const pattern = numbers[`currencyFormats-numberSystem-${system}`]?.standard;
    if (pattern) {
      const trimmed = pattern.trim();
      currencyBefore = trimmed.startsWith('¤');
      const dot = trimmed.indexOf('.');
      if (dot >= 0) {
        const tail = trimmed.slice(dot + 1);
        const match = tail.match(/^0+/);
        currencyDecimals = match ? match[0].length : 0;
      } else {
        currencyDecimals = 0;
      }
    }
  }
  return {
    Currency: currencySymbol,
    CurrencyCode: currencyCode,
    CurrencyBefore: currencyBefore,
    CurrencyDecimals: currencyDecimals,
  };
}

function buildFormat(locale) {
  const dateDoc = loadJSON(path.join(cldrDates, 'main', locale, 'ca-gregorian.json'));
  if (!dateDoc || !dateDoc.main || !dateDoc.main[locale]) {
    return null;
  }
  const gregorian = dateDoc.main[locale].dates.calendars.gregorian;
  const numberDoc = loadJSON(path.join(cldrNumbers, 'main', locale, 'numbers.json'));
  const numbers = numberDoc && numberDoc.main && numberDoc.main[locale] && numberDoc.main[locale].numbers;

  const longDate = convertPattern(gregorian.dateFormats.long, 'date-long');
  const shortDate = convertPattern(gregorian.dateFormats.short, 'date-short');
  const shortTime = convertPattern(gregorian.timeFormats.short, 'time');
  const longTime = shortTime;
  const dateTimeSeparator = gregorian.dateTimeFormats.long || gregorian.dateTimeFormats.standard;
  const shortDateTimeSeparator = gregorian.dateTimeFormats.short || gregorian.dateTimeFormats.standard;

  const monthsWide = gregorian.months.format.wide;
  const monthsAbbreviated = gregorian.months.format.abbreviated || monthsWide;
  const daysWide = gregorian.days.format.wide;
  const daysAbbreviated = gregorian.days.format.abbreviated || daysWide;

  const months = [];
  const monthsShort = [];
  for (let month = 1; month <= 12; month += 1) {
    months.push(monthsWide[String(month)] || monthsWide[month]);
    monthsShort.push(monthsAbbreviated[String(month)] || monthsAbbreviated[month] || monthsWide[String(month)]);
  }

  const weekdays = [];
  const weekdaysShort = [];
  for (const day of WEEKDAYS) {
    weekdays.push(daysWide[day]);
    weekdaysShort.push(daysAbbreviated[day] || daysWide[day]);
  }

  let decimal = '.';
  let thousand = ',';
  let grouping = 3;
  let groupingSecondary = 3;
  if (numbers) {
    const system = numbers.defaultNumberingSystem || 'latn';
    const symbols = numbers[`symbols-numberSystem-${system}`] || numbers['symbols-numberSystem-latn'];
    if (symbols) {
      decimal = symbols.decimal || decimal;
      thousand = symbols.group || thousand;
    }
    const decimalFormat = numbers[`decimalFormats-numberSystem-${system}`]?.standard;
    if (decimalFormat) {
      const groups = decimalFormat
        .split('.')[0]
        .split(',')
        .map((group) => group.replace(/[^0#]/g, ''))
        .filter(Boolean);
      if (groups.length >= 2) {
        grouping = groups[groups.length - 1].length;
        groupingSecondary = groups.length >= 3 ? groups[groups.length - 2].length : grouping;
      }
    }
  }

  const periods = gregorian.dayPeriods.format;
  const region = regionFor(locale);
  const firstDay = WEEKDAY_INDEX[weekData[region] || weekData['001']] ?? 1;
  const currency = currencyFor(locale, numbers);

  return {
    Date: longDate,
    Time: shortTime,
    DateTime: joinDateTime(longDate, longTime, dateTimeSeparator).trim(),
    ShortDate: shortDate,
    ShortDateTime: joinDateTime(shortDate, shortTime, shortDateTimeSeparator).trim(),
    FirstDayOfWeek: firstDay,
    Decimal: decimal,
    Thousand: thousand,
    NumberGrouping: grouping,
    NumberGroupingSecondary: groupingSecondary,
    Currency: currency.Currency,
    CurrencyCode: currency.CurrencyCode,
    CurrencyBefore: currency.CurrencyBefore,
    CurrencyDecimals: currency.CurrencyDecimals,
    Months: months,
    MonthsShort: monthsShort,
    Weekdays: weekdays,
    WeekdaysShort: weekdaysShort,
    AM: pickDayPeriod(periods, 'am') || 'AM',
    PM: pickDayPeriod(periods, 'pm') || 'PM',
    Midnight: pickDayPeriod(periods, 'midnight'),
    Noon: pickDayPeriod(periods, 'noon'),
  };
}

function goString(value) {
  return JSON.stringify(value);
}

function goSlice(values) {
  return '[]string{' + values.map(goString).join(', ') + '}';
}

function render(locale, format) {
  const lines = [];
  lines.push(`\tlocales[${goString(locale)}] = Format{`);
  lines.push(`\t\tDate: ${goString(format.Date)}, Time: ${goString(format.Time)}, DateTime: ${goString(format.DateTime)},`);
  lines.push(`\t\tShortDate: ${goString(format.ShortDate)}, ShortDateTime: ${goString(format.ShortDateTime)}, FirstDayOfWeek: ${format.FirstDayOfWeek},`);
  lines.push(`\t\tDecimal: ${goString(format.Decimal)}, Thousand: ${goString(format.Thousand)}, NumberGrouping: ${format.NumberGrouping}, NumberGroupingSecondary: ${format.NumberGroupingSecondary},`);
  lines.push(`\t\tCurrency: ${goString(format.Currency)}, CurrencyCode: ${goString(format.CurrencyCode)}, CurrencyBefore: ${format.CurrencyBefore}, CurrencyDecimals: ${format.CurrencyDecimals},`);
  lines.push(`\t\tMonths:        ${goSlice(format.Months)},`);
  lines.push(`\t\tMonthsShort:   ${goSlice(format.MonthsShort)},`);
  lines.push(`\t\tWeekdays:      ${goSlice(format.Weekdays)},`);
  lines.push(`\t\tWeekdaysShort: ${goSlice(format.WeekdaysShort)},`);
  lines.push(`\t\tAM: ${goString(format.AM)}, PM: ${goString(format.PM)}, Midnight: ${goString(format.Midnight)}, Noon: ${goString(format.Noon)},`);
  lines.push('\t}');
  return lines.join('\n');
}

function renderCurrency(locale, currency) {
  const lines = [];
  lines.push(`\tif format, ok := locales[${goString(locale)}]; ok && format.CurrencyCode == "" {`);
  lines.push(`\t\tformat.Currency = ${goString(currency.Currency)}`);
  lines.push(`\t\tformat.CurrencyCode = ${goString(currency.CurrencyCode)}`);
  lines.push(`\t\tformat.CurrencyBefore = ${currency.CurrencyBefore ? 'true' : 'false'}`);
  lines.push(`\t\tformat.CurrencyDecimals = ${currency.CurrencyDecimals}`);
  lines.push(`\t\tlocales[${goString(locale)}] = format`);
  lines.push('\t}');
  return lines.join('\n');
}

function main() {
  const curated = curatedLocales();
  const generated = [];
  const seen = new Set();
  for (const locale of available) {
    const key = locale.toLowerCase();
    if (curated.has(key) || seen.has(key)) {
      continue;
    }
    const format = buildFormat(locale);
    if (!format) {
      continue;
    }
    if (format.Months.some((value) => !value) || format.Weekdays.some((value) => !value)) {
      continue;
    }
    seen.add(key);
    generated.push([key, format]);
  }
  generated.sort((a, b) => a[0].localeCompare(b[0]));

  const parts = [];
  parts.push('// Code generated by tools/genlocales; DO NOT EDIT.');
  parts.push('');
  parts.push('package formats');
  parts.push('');
  parts.push('func init() {');
  for (const [locale, format] of generated) {
    parts.push(render(locale, format));
  }
  parts.push('}');
  parts.push('');

  fs.writeFileSync(output, parts.join('\n'));
  console.log(`generated ${generated.length} locales in ${path.relative(root, output)}`);

  const currencies = [];
  const originalLocale = new Map(available.map((locale) => [locale.toLowerCase(), locale]));
  const seenCurrencies = new Set();
  const currencyLocales = new Set(available.map((locale) => locale.toLowerCase()));
  for (const locale of curated) {
    currencyLocales.add(locale);
  }
  for (const key of currencyLocales) {
    if (seenCurrencies.has(key)) {
      continue;
    }
    const sourceLocale = originalLocale.get(key) || key;
    const numberDoc = loadJSON(path.join(cldrNumbers, 'main', sourceLocale, 'numbers.json'));
    const numbers = numberDoc && numberDoc.main && numberDoc.main[sourceLocale] && numberDoc.main[sourceLocale].numbers;
    seenCurrencies.add(key);
    currencies.push([key, currencyFor(sourceLocale, numbers)]);
  }
  currencies.sort((a, b) => a[0].localeCompare(b[0]));

  const currencyParts = [];
  currencyParts.push('// Code generated by tools/genlocales; DO NOT EDIT.');
  currencyParts.push('');
  currencyParts.push('package formats');
  currencyParts.push('');
  currencyParts.push('func init() {');
  for (const [locale, currency] of currencies) {
    currencyParts.push(renderCurrency(locale, currency));
  }
  currencyParts.push('}');
  currencyParts.push('');
  fs.writeFileSync(currencyOutput, currencyParts.join('\n'));
  console.log(`generated currency data for ${currencies.length} locales in ${path.relative(root, currencyOutput)}`);

  const numbersParts = [];
  numbersParts.push('// Code generated by tools/genlocales; DO NOT EDIT.');
  numbersParts.push('');
  numbersParts.push('package formats');
  numbersParts.push('');
  numbersParts.push('func init() {');
  for (const [key] of currencies) {
    const sourceLocale = originalLocale.get(key) || key;
    const numberDoc = loadJSON(path.join(cldrNumbers, 'main', sourceLocale, 'numbers.json'));
    const numbers = numberDoc && numberDoc.main && numberDoc.main[sourceLocale] && numberDoc.main[sourceLocale].numbers;
    numbersParts.push(renderNumberExtras(key, numberExtras(sourceLocale, numbers)));
  }
  numbersParts.push('}');
  numbersParts.push('');
  fs.writeFileSync(numberOutput, numbersParts.join('\n'));
  console.log(`generated number extras for ${currencies.length} locales in ${path.relative(root, numberOutput)}`);
}

main();
