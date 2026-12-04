package series

import "strings"

// Diacritical.Net 1.0.5 and Sonarr's AdditionalDiacriticsProvider map characters,
// not combining sequences; generic Unicode decomposition would give different titles.
/*
MIT License

Copyright (c) 2019 Anthony Halliday

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/
var diacritics = func() map[rune]string {
	out := make(map[rune]string)
	for plain, letters := range map[string]string{
		"A":   "ÁĂẮẶẰẲẴǍÂẤẬẦẨẪÄǞȦǠẠȀÀẢȂĀĄÅǺḀȺÃⱯᴀ",
		"AA":  "Ꜳ",
		"AE":  "ÆǼǢᴁ",
		"AO":  "Ꜵ",
		"AU":  "Ꜷ",
		"AV":  "ꜸꜺ",
		"AY":  "Ꜽ",
		"B":   "ḂḄƁḆɃƂʙᴃ",
		"C":   "ĆČÇḈĈĊƇȻꜾᴄ",
		"D":   "ĎḐḒḊḌƊḎǲǅĐƋꝹᴅÐ",
		"DZ":  "ǱǄ",
		"E":   "ÉĔĚȨḜÊẾỆỀỂỄḘËĖẸȄÈẺȆĒḖḔĘɆẼḚƐƎᴇⱻ",
		"ET":  "Ꝫ",
		"F":   "ḞƑꝻꜰ",
		"G":   "ǴĞǦĢĜĠƓḠǤꝽɢʛ",
		"H":   "ḪȞḨĤⱧḦḢḤĦʜ",
		"I":   "ÍĬǏÎÏḮİỊȈÌỈȊĪĮƗĨḬɪ",
		"IJ":  "Ĳ",
		"IS":  "Ꝭ",
		"J":   "ĴɈᴊ",
		"K":   "ḰǨĶⱩꝂḲƘḴꝀꝄᴋ",
		"L":   "ĹȽĽĻḼḶḸⱠꝈḺĿⱢǈŁꞀʟᴌ",
		"LJ":  "Ǉ",
		"M":   "ḾṀṂⱮƜᴍ",
		"N":   "ŃŇŅṊṄṆǸƝṈȠǋÑɴᴎ",
		"NJ":  "Ǌ",
		"O":   "ÓŎǑÔỐỘỒỔỖÖȪȮȰỌŐȌÒỎƠỚỢỜỞỠȎꝊꝌŌṒṐƟǪǬØǾÕṌṎȬƆᴏᴐ",
		"OE":  "Œɶ",
		"OI":  "Ƣ",
		"OO":  "Ꝏ",
		"OU":  "Ȣᴕ",
		"P":   "ṔṖꝒƤꝔⱣꝐᴘ",
		"Q":   "ꝘꝖ",
		"R":   "ꞂŔŘŖṘṚṜȐȒṞɌⱤʁʀᴙᴚ",
		"S":   "ꞄŚṤŠṦŞŜȘṠṢṨꜱ",
		"SS":  "ẞ",
		"T":   "ꞆŤŢṰȚȾṪṬƬṮƮŦᴛ",
		"TZ":  "Ꜩ",
		"U":   "ÚŬǓÛṶÜǗǙǛǕṲỤŰȔÙỦƯỨỰỪỬỮȖŪṺŲŮŨṸṴᴜ",
		"V":   "ɅꝞṾƲṼᴠ",
		"VY":  "Ꝡ",
		"W":   "ẂŴẄẆẈẀⱲᴡ",
		"X":   "ẌẊ",
		"Y":   "ÝŶŸẎỴỲƳỶỾȲɎỸʏ",
		"Z":   "ŹŽẐⱫŻẒȤẔƵᴢ",
		"a":   "áăắặằẳẵǎâấậầẩẫäǟȧǡạȁàảȃāąᶏẚåǻḁⱥãɐₐ",
		"aa":  "ꜳ",
		"ae":  "æǽǣᴂ",
		"ao":  "ꜵ",
		"au":  "ꜷ",
		"av":  "ꜹꜻ",
		"ay":  "ꜽ",
		"b":   "ḃḅɓḇᵬᶀƀƃ",
		"c":   "ćčçḉĉɕċƈȼↄꜿ",
		"d":   "ďḑḓȡḋḍɗᶑḏᵭᶁđɖƌꝺð",
		"dz":  "ǳǆ",
		"e":   "éĕěȩḝêếệềểễḙëėẹȅèẻȇēḗḕⱸęᶒɇẽḛɛᶓɘǝₑ",
		"et":  "ꝫ",
		"f":   "ḟƒᵮᶂꝼ",
		"ff":  "ﬀ",
		"ffi": "ﬃ",
		"ffl": "ﬄ",
		"fi":  "ﬁ",
		"fl":  "ﬂ",
		"g":   "ǵğǧģĝġɠḡᶃǥᵹɡᵷ",
		"h":   "ḫȟḩĥⱨḧḣḥɦẖħɥʮʯ",
		"hv":  "ƕ",
		"i":   "ıíĭǐîïḯịȉìỉȋīįᶖɨĩḭᴉᵢ",
		"ij":  "ĳ",
		"is":  "ꝭ",
		"j":   "ȷɟʄǰĵʝɉⱼ",
		"k":   "ḱǩķⱪꝃḳƙḵᶄꝁꝅʞ",
		"l":   "ĺƚɬľļḽȴḷḹⱡꝉḻŀɫᶅɭłꞁ",
		"lj":  "ǉ",
		"m":   "ḿṁṃɱᵯᶆɯɰ",
		"n":   "ńňņṋȵṅṇǹɲṉƞᵰᶇɳñ",
		"nj":  "ǌ",
		"o":   "ɵóŏǒôốộồổỗöȫȯȱọőȍòỏơớợờởỡȏꝋꝍⱺōṓṑǫǭøǿõṍṏȭɔᶗᴑᴓₒ",
		"oe":  "ᴔœ",
		"oi":  "ƣ",
		"oo":  "ꝏ",
		"ou":  "ȣ",
		"p":   "ṕṗꝓƥᵱᶈꝕᵽꝑ",
		"q":   "ꝙʠɋꝗ",
		"r":   "ꞃŕřŗṙṛṝȑɾᵳȓṟɼᵲᶉɍɽɿɹɻɺⱹᵣ",
		"s":   "ꞅſẜẛẝśṥšṧşŝșṡṣṩʂᵴᶊȿ",
		"ss":  "ß",
		"st":  "ﬆ",
		"t":   "ꞇťţṱțȶẗⱦṫṭƭṯᵵƫʈŧʇ",
		"th":  "ᵺþ",
		"tz":  "ꜩ",
		"u":   "ᴝúŭǔûṷüǘǚǜǖṳụűȕùủưứựừửữȗūṻųᶙůũṹṵᵤ",
		"ue":  "ᵫ",
		"um":  "ꝸ",
		"v":   "ʌⱴꝟṿʋᶌⱱṽᵥ",
		"vy":  "ꝡ",
		"w":   "ʍẃŵẅẇẉẁⱳẘ",
		"x":   "ẍẋᶍₓ",
		"y":   "ʎýŷÿẏỵỳƴỷỿȳẙɏỹ",
		"z":   "źžẑʑⱬżẓȥẕᵶᶎʐƶɀ",
	} {
		for _, r := range letters {
			out[r] = plain
		}
	}
	return out
}()

func removeDiacritics(value string) string {
	for i, char := range value {
		if plain, ok := diacritics[char]; ok {
			var out strings.Builder
			out.Grow(len(value))
			out.WriteString(value[:i])
			out.WriteString(plain)
			for _, remainder := range value[i+len(string(char)):] {
				if replacement, ok := diacritics[remainder]; ok {
					out.WriteString(replacement)
				} else {
					out.WriteRune(remainder)
				}
			}
			return out.String()
		}
	}
	return value
}
