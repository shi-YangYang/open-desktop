const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']

// Keep tiny files distinguishable from empty ones, and large files readable
// in a phone's single status line.
export function fileSize(bytes: number) {
  let unit = 0
  while (bytes >= 1024 && unit < units.length - 1) {
    bytes /= 1024
    unit++
  }
  const digits = unit === 0 || Number.isInteger(bytes) ? 0 : bytes < 10 ? 2 : 1
  return bytes.toFixed(digits) + ' ' + units[unit]
}
