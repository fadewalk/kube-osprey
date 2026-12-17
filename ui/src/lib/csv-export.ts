function flattenValue(
  value: unknown,
  prefix: string,
  out: Record<string, string>,
  depth: number
) {
  if (value === null || value === undefined) {
    out[prefix] = ''
    return
  }
  if (
    typeof value === 'string' ||
    typeof value === 'number' ||
    typeof value === 'boolean'
  ) {
    out[prefix] = String(value)
    return
  }
  if (Array.isArray(value)) {
    out[prefix] = JSON.stringify(value)
    return
  }
  if (typeof value === 'object') {
    if (depth >= 2 || prefix.endsWith('managedFields')) {
      out[prefix] = JSON.stringify(value)
      return
    }
    for (const [key, child] of Object.entries(
      value as Record<string, unknown>
    )) {
      flattenValue(child, prefix ? `${prefix}.${key}` : key, out, depth + 1)
    }
    return
  }
  out[prefix] = String(value)
}

function escapeCell(cell: string): string {
  if (/[",\n\r]/.test(cell)) {
    return `"${cell.replace(/"/g, '""')}"`
  }
  return cell
}

export function objectsToCSV(rows: unknown[]): string {
  if (rows.length === 0) return ''
  const flatRows = rows.map((row) => {
    const flat: Record<string, string> = {}
    flattenValue(row, '', flat, 0)
    return flat
  })
  const headers = Array.from(
    new Set(flatRows.flatMap((row) => Object.keys(row)))
  ).sort()
  return [
    headers.map(escapeCell).join(','),
    ...flatRows.map((row) =>
      headers.map((header) => escapeCell(row[header] ?? '')).join(',')
    ),
  ].join('\r\n')
}

export function exportResourcesAsCSV(rows: unknown[], resourceName: string) {
  const csv = objectsToCSV(rows)
  if (!csv) return
  const blob = new Blob([`\ufeff${csv}`], {
    type: 'text/csv;charset=utf-8;',
  })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  const stamp = new Date().toISOString().slice(0, 10)
  link.download = `${resourceName}-${stamp}.csv`
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}
