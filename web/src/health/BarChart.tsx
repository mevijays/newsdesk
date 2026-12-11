import { useEffect, useId, useRef, useSyncExternalStore } from 'react'

export interface Bar {
  label: string
  value: number
}

interface Props {
  caption: string
  /** Heading of the first column of the table, such as "Day" or "Author". */
  labelHeading: string
  bars: Bar[]
  horizontal?: boolean
  /** Shown instead of the chart when every value is zero. */
  empty: string
}

/** Changes whenever light or dark changes, by the app's setting or the system's. */
function useThemeKey() {
  return useSyncExternalStore(
    (notify) => {
      const media = matchMedia('(prefers-color-scheme: dark)')
      media.addEventListener('change', notify)
      const watcher = new MutationObserver(notify)
      watcher.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
      return () => {
        media.removeEventListener('change', notify)
        watcher.disconnect()
      }
    },
    () => `${document.documentElement.dataset.theme ?? ''}|${matchMedia('(prefers-color-scheme: dark)').matches}`,
  )
}

/** The theme's colours as the canvas needs them; CSS variables do not reach it. */
function themeColors(probeParent: HTMLElement) {
  const probe = document.createElement('span')
  probe.hidden = true
  probeParent.append(probe)
  const read = (name: string) => {
    probe.style.color = `var(--color-${name})`
    return getComputedStyle(probe).color
  }
  const colors = { bar: read('accent'), text: read('soft'), grid: read('line'), font: getComputedStyle(probeParent).fontFamily }
  probe.remove()
  return colors
}

/** Cuts between letters as the reader sees them, so that Hindi conjuncts stay whole. */
function shorten(s: string, max = 22): string {
  const letters = [...new Intl.Segmenter(undefined, { granularity: 'grapheme' }).segment(s)].map((x) => x.segment)
  return letters.length > max ? `${letters.slice(0, max - 1).join('').trimEnd()}…` : s
}

/**
 * A bar chart with the same numbers in a table, for screen readers and for
 * anyone who prefers to read them. Chart.js is loaded on first use.
 */
export function BarChart({ caption, labelHeading, bars, horizontal, empty }: Props) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const theme = useThemeKey()
  const id = useId()
  const total = bars.reduce((n, b) => n + b.value, 0)
  const key = JSON.stringify(bars)

  useEffect(() => {
    // Every supported browser has ResizeObserver, which Chart.js needs; test pages do not.
    if (!total || typeof ResizeObserver === 'undefined' || !canvas.current) return
    let gone = false
    let destroy = () => {}
    void import('./chartjs').then(({ Chart }) => {
      const el = canvas.current
      if (gone || !el) return
      const c = themeColors(el.parentElement!)
      const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches
      const data: Bar[] = JSON.parse(key)
      const chart = new Chart(el, {
        type: 'bar',
        data: {
          labels: data.map((b) => b.label),
          datasets: [{ data: data.map((b) => b.value), backgroundColor: c.bar, borderRadius: 3, maxBarThickness: 28 }],
        },
        options: {
          indexAxis: horizontal ? 'y' : 'x',
          responsive: true,
          maintainAspectRatio: false,
          animation: reduced ? false : { duration: 250 },
          font: { family: c.font },
          plugins: { tooltip: { callbacks: { title: (items) => data[items[0]!.dataIndex]!.label } } },
          scales: {
            [horizontal ? 'x' : 'y']: { beginAtZero: true, ticks: { precision: 0, color: c.text }, grid: { color: c.grid }, border: { display: false } },
            [horizontal ? 'y' : 'x']: {
              ticks: { color: c.text, autoSkip: !horizontal, maxRotation: 0, callback: (_, i) => shorten(data[i]?.label ?? '') },
              grid: { display: false },
            },
          },
        },
      })
      destroy = () => chart.destroy()
    }).catch(() => {
      // The table below still shows every number.
    })
    return () => {
      gone = true
      destroy()
    }
  }, [key, horizontal, theme, total])

  const top = bars.reduce<Bar | undefined>((best, b) => (!best || b.value > best.value ? b : best), undefined)
  const summary = top ? `Bar chart. Highest: ${top.label}, ${top.value}. Every value is in the table that follows.` : ''
  const height = horizontal ? Math.max(120, bars.length * 30 + 40) : 220

  return (
    <figure aria-labelledby={id}>
      <figcaption id={id} className="mb-2 font-semibold">
        {caption}
      </figcaption>
      {total === 0 ? (
        <p className="text-soft">{empty}</p>
      ) : (
        <>
          <div className="relative" style={{ height }}>
            <canvas ref={canvas} role="img" aria-label={summary} />
          </div>
          <details className="mt-2 text-sm">
            <summary className="cursor-pointer text-accent underline underline-offset-3">Show as a table</summary>
            <table className="mt-2 w-full max-w-md">
              <caption className="sr-only">{caption}</caption>
              <thead>
                <tr className="border-b border-line text-start text-faint">
                  <th scope="col" className="py-1 pe-4 text-start font-normal">
                    {labelHeading}
                  </th>
                  <th scope="col" className="py-1 text-end font-normal">
                    Stories
                  </th>
                </tr>
              </thead>
              <tbody>
                {bars.map((b, i) => (
                  <tr key={i} className="border-b border-line last:border-0">
                    <th scope="row" dir="auto" className="py-1 pe-4 text-start font-normal">
                      {b.label}
                    </th>
                    <td className="py-1 text-end tabular-nums">{b.value.toLocaleString()}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </details>
        </>
      )}
    </figure>
  )
}
