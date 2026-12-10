import { useState } from 'react'
import { format } from 'date-fns'
import { enUS, zhCN } from 'date-fns/locale'
import { Calendar as CalendarIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Calendar } from '@/components/ui/calendar'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'

type DatePickerProps = {
  id?: string
  selected: Date | undefined
  onSelect: (date: Date | undefined) => void
  placeholder?: string
}

export function DatePicker({
  id,
  selected,
  onSelect,
  placeholder,
}: DatePickerProps) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const locale = i18n.resolvedLanguage === 'zh-CN' ? zhCN : enUS

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          type='button'
          variant='outline'
          data-empty={!selected}
          className='w-full justify-start text-start font-normal data-[empty=true]:text-muted-foreground'
        >
          <span>{selected ? format(selected, 'PP', { locale }) : placeholder ?? t('common.pickDate')}</span>
          <CalendarIcon data-icon='inline-end' className='ms-auto' />
        </Button>
      </PopoverTrigger>
      <PopoverContent align='start' className='w-auto p-0' aria-labelledby={id}>
        <Calendar
          mode='single'
          captionLayout='dropdown'
          locale={locale}
          defaultMonth={selected}
          autoFocus
          selected={selected}
          onSelect={(date) => {
            onSelect(date)
            setOpen(false)
          }}
          formatters={{
            formatMonthDropdown: (date) =>
              format(date, locale === zhCN ? 'LLLL' : 'LLL', { locale }),
          }}
          labels={{
            labelMonthDropdown: () => t('common.pickMonth'),
            labelYearDropdown: () => t('common.pickYear'),
          }}
        />
      </PopoverContent>
    </Popover>
  )
}
