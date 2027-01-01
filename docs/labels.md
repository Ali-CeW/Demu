# Label variables

[Türkçe](labels.tr.md)

A variable is a word in curly brackets, for example `{model}`. Write it into a text, a QR code or a barcode, and the
program replaces it with the value of the disk when it prints. You design a label once and use it for every disk.

![The label designer](guide/labels.png)

- [Use a variable](#use-a-variable)
- [All variables](#all-variables)
- [Examples](#examples)
- [Good to know](#good-to-know)

## Use a variable

1. Open **Labels** and choose a template.
2. Click a text on the label, or add one with **Text**, **QR code** or **Barcode**.
3. On the right, under **Content**, choose a field from **Insert a field**, or type the variable yourself.
4. Below the label, choose a disk next to **Preview with** to see the real values.

You can mix variables with your own words: `S/N {serial}` prints `S/N S6PTNM0T512345K`.

## All variables

| Variable | Prints | Example |
| --- | --- | --- |
| `{model}` | Model name that the disk reports | Samsung SSD 870 EVO 1TB |
| `{serial}` | Serial number. Use it to find the disk again | S6PTNM0T512345K |
| `{capacity}` | Size of the disk | 1 TB |
| `{type}` | HDD, SSD or NVMe | SSD |
| `{connection}` | How the disk is connected at the moment | USB |
| `{firmware}` | Firmware version of the disk | SVT02B6Q |
| `{health}` | Health in percent. `?` if the disk gives no health data | 96% |
| `{status}` | The rating in words: Healthy, Worn, Replace or Unknown | Healthy |
| `{hours}` | How long the disk has been switched on, in hours | 11,820 hours |
| `{days}` | The same time, easier to read | 492 days |
| `{cycles}` | How often the disk was switched on | 402 |
| `{written}` | All data ever written to the disk. Shows the wear of an SSD | 41 TB |
| `{bad_sectors}` | Number of damaged places on the disk. Should be 0 | 0 |
| `{temperature}` | Temperature at the last reading | 34°C |
| `{date}` | Date of printing | 1/1/27 |
| `{time}` | Time of printing | 5:44 PM |
| `{company}` | Your company name from **Settings** | Example Ltd. |
| `{note}` | The note that you type in the print window, different for every print | Customer 1042 |

For pictures there is one more: the picture `{logo}` is the logo from **Settings**. Change it there, and every label
uses the new one.

## Examples

**QR code with everything about the disk.** A phone shows this text when it scans the code:

```text
{model}
S/N {serial}
{capacity}
{health} {status}
{date}
```

**QR code that opens a page of your own inventory.** Replace the address with yours:

```text
https://inventory.example.com/disk/{serial}
```

**Barcode for a hand scanner:** `{serial}`

**Shelf label:** `{capacity} {type}, {health}` prints `1 TB SSD, 96%`

**Who tested it and when:** `Tested by {company} on {date}`

## Good to know

- Write variables in lower case and without spaces. An unknown word such as `{modell}` stays on the label as it is, so that you
  see the mistake.
- A value that the disk does not report prints as `–`.
- Numbers, dates and ratings follow the language of the program. In Turkish `{health}` prints `%96` and `{status}` prints
  `Sağlam`.
- Barcodes (Code 128) take only plain letters, digits and signs. `{serial}` is the best choice. Use a QR code for
  values such as `{temperature}` or for other alphabets.
- Long text gets smaller until it fits into its box. Make the box larger if it becomes too small to read.
- **Export** saves a label as a file, with the variables in it. Others can **Import** it.
