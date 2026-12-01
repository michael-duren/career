import type { ReactNode } from 'react';
import { Label } from '../ui';
import { cn } from '../../lib/utils';

/** The three Napkin math pages (docs/napkin/spec.md, "Pages"). */
export type NapkinPage = 'play' | 'history' | 'numbers';

const PAGES: readonly { page: NapkinPage; href: string; label: string }[] = [
  { page: 'play', href: '/napkin', label: 'Play' },
  { page: 'history', href: '/napkin/history', label: 'History' },
  { page: 'numbers', href: '/napkin/numbers', label: 'Numbers' },
];

// NapkinHeader: a Napkin page's label, title and the links between the three pages, with optional
// content on the right (the play page's stats).
export function NapkinHeader({
  label,
  title,
  current,
  children,
}: {
  label: string;
  title: string;
  current: NapkinPage;
  children?: ReactNode;
}) {
  return (
    <header className="flex flex-wrap items-end justify-between gap-x-6 gap-y-4">
      <div className="flex flex-col gap-1.5 md:gap-2">
        <Label>{label}</Label>
        <h1 className="m-0 font-extralight !text-[40px] !leading-[0.9] md:!text-[52px]">{title}</h1>
        <nav aria-label="Napkin math pages" className="mt-1">
          <ul className="m-0 flex list-none gap-4 p-0">
            {PAGES.map(item => (
              <li key={item.page}>
                <a
                  href={item.href}
                  aria-current={item.page === current ? 'page' : undefined}
                  className={cn(
                    'ui-label inline-block border-b py-1 no-underline hover:!text-ink',
                    item.page === current ? 'border-ink !text-ink' : 'border-transparent',
                  )}
                >
                  {item.label}
                </a>
              </li>
            ))}
          </ul>
        </nav>
      </div>
      {children}
    </header>
  );
}
