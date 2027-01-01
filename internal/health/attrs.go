package health

var attributeNames = map[int]string{
	1: "Raw read error rate", 2: "Throughput performance", 3: "Spin-up time", 4: "Start/stop count",
	5: "Reallocated sectors", 6: "Read channel margin", 7: "Seek error rate", 8: "Seek time performance",
	9: "Power-on hours", 10: "Spin retry count", 11: "Calibration retry count", 12: "Power cycle count",
	13: "Soft read error rate", 22: "Helium level", 160: "Uncorrectable sectors on read or write",
	161: "Valid spare blocks", 163: "Initial invalid blocks", 164: "Total erase count",
	165: "Maximum erase count", 166: "Minimum erase count", 167: "Average erase count",
	168: "Maximum erase count of specification", 169: "Remaining life", 170: "Available reserved space",
	171: "Program fail count", 172: "Erase fail count", 173: "Average erase count",
	174: "Unexpected power loss count", 175: "Program fail count (chip)", 176: "Erase fail count (chip)",
	177: "Wear leveling count", 178: "Used reserved blocks (chip)", 179: "Used reserved blocks (total)",
	180: "Unused reserved blocks (total)", 181: "Program fail count (total)", 182: "Erase fail count (total)",
	183: "Runtime bad blocks", 184: "End-to-end errors", 187: "Reported uncorrectable errors",
	188: "Command timeouts", 189: "High fly writes", 190: "Airflow temperature", 191: "Shock error rate",
	192: "Power-off retract count", 193: "Load cycle count", 194: "Temperature", 195: "Hardware ECC recovered",
	196: "Reallocation events", 197: "Pending sectors", 198: "Uncorrectable sectors",
	199: "Interface CRC errors", 200: "Write error rate", 201: "Soft read error rate",
	202: "Remaining life", 204: "Soft ECC corrections", 206: "Write error rate", 210: "RAIN recovered errors",
	218: "Interface CRC errors", 220: "Disk shift", 222: "Loaded hours", 223: "Load retry count",
	224: "Load friction", 225: "Load cycle count", 226: "Load-in time", 230: "Media wear indicator",
	231: "Remaining life", 232: "Available reserved space", 233: "Media wear indicator",
	234: "NAND data written", 235: "Power loss protection events", 240: "Head flying hours",
	241: "Total data written", 242: "Total data read", 245: "Maximum erase count",
	246: "Total data written", 247: "Host program pages", 248: "Background program pages",
	249: "NAND data written", 250: "Read error retry rate", 251: "Minimum spare blocks remaining", 254: "Free fall events",
}

// Names that differ on hard disks.
var hddNames = map[int]string{
	202: "Data address mark errors", 206: "Flying height", 230: "Head amplitude", 231: "Temperature",
}

func attributeName(id int, ssd bool) string {
	if n := hddNames[id]; n != "" && !ssd {
		return n
	}
	if n := attributeNames[id]; n != "" {
		return n
	}
	return "Vendor specific"
}
