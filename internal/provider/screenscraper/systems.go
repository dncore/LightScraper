package screenscraper

import "strings"

// systemIDs maps Batocera/EmulationStation folder names (lower-case) to
// ScreenScraper numeric platform identifiers. Values follow the public
// ScreenScraper platform catalogue (cross-checked against Skyscraper's
// platforms_idmap.csv). Unknown folders return "" and are queried without a
// platform filter rather than guessing an ID.
var systemIDs = map[string]string{
	"3do": "29", "amiga": "64", "amstradcpc": "65", "apple2": "86",
	"arcade": "75", "fba": "75", "mame": "75", "mame-advmame": "75",
	"mame-libretro": "75", "mame-mame4all": "75", "fbneo": "75",
	"atari2600": "26", "atari5200": "40", "atari7800": "41",
	"atari800": "43", "atarijaguar": "27", "atarilynx": "28", "atarist": "42",
	"c64": "66", "coleco": "48", "dreamcast": "23", "fds": "106",
	"gameandwatch": "52", "gamegear": "21", "gb": "9", "gbc": "10", "gba": "12",
	"gc": "13", "gamecube": "13", "intellivision": "115", "macintosh": "146",
	"mastersystem": "2", "megadrive": "1", "genesis": "1", "megacd": "20",
	"msx": "113", "msx2": "116", "n64": "14", "n64dd": "122", "nds": "15",
	"neogeo": "142", "neogeocd": "70", "nes": "3", "famicom": "3",
	"ngp": "25", "ngpc": "82", "pc": "135", "pc88": "221", "pc98": "208",
	"pcengine": "31", "pce": "31", "tg16": "31", "pcenginecd": "114",
	"pcfx": "72", "pico8": "234", "pokemini": "211", "ps2": "58", "ps3": "59",
	"psp": "61", "psvita": "62", "psx": "57", "playstation": "57",
	"saturn": "22", "scummvm": "123", "sega32x": "19", "segacd": "20",
	"mega32x": "19", "megadrive32x": "19", "sg-1000": "109", "snes": "4",
	"superfamicom": "4", "snes9x": "4", "vectrex": "102", "virtualboy": "11",
	"vb": "11", "wii": "16", "wiiu": "18", "wonderswan": "45",
	"wonderswancolor": "46", "wswan": "45", "wswanc": "46",
	"x68000": "79", "zx81": "77", "zxspectrum": "76", "switch": "225",
	"xbox": "32", "xbox360": "33", "naomi": "56", "atomiswave": "53",
	"daphne": "49", "portmaster": "135", "ports": "135",
}

// SystemID returns the ScreenScraper systemeid for a Batocera system folder
// name, or "" when the folder is not mapped.
func SystemID(folder string) string {
	key := strings.ToLower(strings.TrimSpace(folder))
	if key == "" {
		return ""
	}
	return systemIDs[key]
}
