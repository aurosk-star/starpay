import { expect, test } from 'bun:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { Calendar } from './calendar'

test('renders shadcn select triggers for month and year navigation', () => {
  const markup = renderToStaticMarkup(
    <Calendar
      mode='single'
      captionLayout='dropdown'
      defaultMonth={new Date(2026, 11, 1)}
      labels={{
        labelMonthDropdown: () => '选择月份',
        labelYearDropdown: () => '选择年份',
      }}
    />
  )

  const labels = (markup.match(/<button\s[^>]*>/g) ?? [])
    .filter((button) =>
      button.includes('data-slot="select-trigger"') &&
      button.includes('role="combobox"')
    )
    .map((button) => button.match(/aria-label="([^"]+)"/)?.[1])

  expect(labels.sort()).toEqual(['选择年份', '选择月份'])
})
