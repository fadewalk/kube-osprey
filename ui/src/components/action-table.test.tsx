import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { ActionTable } from './action-table'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (_key: string, defaultValue?: string) => defaultValue ?? _key,
  }),
}))

interface Row {
  name: string
  count: number
}

const data: Row[] = [
  { name: 'beta', count: 2 },
  { name: 'alpha', count: 1 },
  { name: 'gamma', count: 3 },
]

function renderTable() {
  render(
    <ActionTable<Row>
      data={data}
      actions={[]}
      columns={[
        {
          accessorKey: 'name',
          meta: { sortable: true },
          header: 'Name',
          cell: ({ row }) => row.original.name,
        },
        {
          accessorKey: 'count',
          header: 'Count',
          cell: ({ row }) => String(row.original.count),
        },
      ]}
    />
  )
}

function bodyNames() {
  return screen
    .getAllByRole('row')
    .slice(1)
    .map((row) => within(row).getAllByRole('cell')[0].textContent)
}

describe('ActionTable sorting', () => {
  it('keeps the original order until a sortable header is clicked', () => {
    renderTable()
    expect(bodyNames()).toEqual(['beta', 'alpha', 'gamma'])
  })

  it('sorts ascending then descending and exposes aria-sort', () => {
    renderTable()
    const sortButton = screen.getByRole('button', { name: 'name: sort' })

    fireEvent.click(sortButton)
    expect(bodyNames()).toEqual(['alpha', 'beta', 'gamma'])
    expect(screen.getByRole('columnheader', { name: /Name/ })).toHaveAttribute(
      'aria-sort',
      'ascending'
    )

    fireEvent.click(sortButton)
    expect(bodyNames()).toEqual(['gamma', 'beta', 'alpha'])
    expect(screen.getByRole('columnheader', { name: /Name/ })).toHaveAttribute(
      'aria-sort',
      'descending'
    )
  })

  it('does not render a sort control for columns without sortable meta', () => {
    renderTable()
    expect(
      screen.queryByRole('button', { name: 'count: sort' })
    ).not.toBeInTheDocument()
  })
})
