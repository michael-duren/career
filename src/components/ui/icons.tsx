import type { ReactNode, SVGProps } from 'react';
import { cn } from '../../lib/utils';
import { ITEM_TYPE_PATHS, ITEM_TYPE_VIEWBOX } from '../../../public/ui/item-type-icons.js';

// Thin line icons (1px stroke, currentColor), never filled. Decorative (aria-hidden): the
// control around an icon carries the accessible name (IconButton's label, for example).
export type IconProps = Omit<SVGProps<SVGSVGElement>, 'children'> & { size?: number };

function icon(name: string, paths: ReactNode, viewBox = 16) {
  function Icon({ size = 16, className, ...props }: IconProps) {
    return (
      <svg
        width={size}
        height={size}
        viewBox={`0 0 ${String(viewBox)} ${String(viewBox)}`}
        aria-hidden="true"
        focusable="false"
        className={cn('ui-icon', className)}
        {...props}
      >
        {paths}
      </svg>
    );
  }
  Icon.displayName = `${name}Icon`;
  return Icon;
}

export const SearchIcon = icon(
  'Search',
  <>
    <circle cx="6" cy="6" r="4.5" />
    <path d="M9.5 9.5 L13 13" />
  </>,
  14,
);
export const SettingsIcon = icon(
  'Settings',
  <>
    <circle cx="8" cy="8" r="2.5" />
    <path d="M8 1 V3.5 M8 12.5 V15 M1 8 H3.5 M12.5 8 H15 M3 3 L4.8 4.8 M11.2 11.2 L13 13 M3 13 L4.8 11.2 M11.2 4.8 L13 3" />
  </>,
);
export const PlusIcon = icon('Plus', <path d="M8 2 V14 M2 8 H14" />);
export const CloseIcon = icon('Close', <path d="M3 3 L13 13 M13 3 L3 13" />);
export const EditIcon = icon('Edit', <path d="M10.5 2.5 L13.5 5.5 L5.5 13.5 H2.5 V10.5 Z M9 4 L12 7" />);
export const DeleteIcon = icon(
  'Delete',
  <path d="M2.5 4 H13.5 M6 4 V2.5 H10 V4 M4 4 L4.8 13.5 H11.2 L12 4 M6.5 6.5 V11 M9.5 6.5 V11" />,
);
export const NoteIcon = icon(
  'Note',
  <path d="M3 2.5 H13 V10 L9.5 13.5 H3 Z M13 10 H9.5 V13.5 M5.5 5.5 H10.5 M5.5 8 H8.5" />,
);
export const CheckIcon = icon('Check', <path d="M2.5 8.5 L6.5 12 L13.5 3.5" />);
export const ChevronLeftIcon = icon('ChevronLeft', <path d="M10 3 L5 8 L10 13" />);
export const ChevronRightIcon = icon('ChevronRight', <path d="M6 3 L11 8 L6 13" />);
export const ChevronDownIcon = icon('ChevronDown', <path d="M3 6 L8 11 L13 6" />);
export const ArrowRightIcon = icon('ArrowRight', <path d="M2 8 H14 M10 4 L14 8 L10 12" />);
export const ExternalIcon = icon(
  'External',
  <path d="M9 2.5 H13.5 V7 M13.5 2.5 L7 9 M11.5 9.5 V13.5 H2.5 V4.5 H6.5" />,
);
export const MenuIcon = icon('Menu', <path d="M2 4 H14 M2 8 H14 M2 12 H14" />);
export const HomeIcon = icon('Home', <path d="M2 7.5 L8 2.5 L14 7.5 M3.5 6.5 V13.5 H12.5 V6.5" />);
export const CalendarIcon = icon(
  'Calendar',
  <>
    <rect x="2" y="3.5" width="12" height="10" />
    <path d="M2 6.5 H14 M5 2 V5 M11 2 V5" />
  </>,
);
export const ClockIcon = icon(
  'Clock',
  <>
    <circle cx="8" cy="8" r="6" />
    <path d="M8 4.5 V8 L10.5 9.5" />
  </>,
);
export const MicIcon = icon(
  'Mic',
  <>
    <rect x="6" y="2" width="4" height="7.5" rx="2" />
    <path d="M3.5 8 A4.5 4.5 0 0 0 12.5 8 M8 12.5 V14.5" />
  </>,
);
export const LinkIcon = icon(
  'Link',
  <path d="M6.5 9.5 L9.5 6.5 M7 4.5 L8.5 3 A2.5 2.5 0 0 1 13 6.5 L11.5 8 M9 11.5 L7.5 13 A2.5 2.5 0 0 1 3 9.5 L4.5 8" />,
);
// Skipped: a circle with a slash (drawn in --accent by the caller).
export const SkippedIcon = icon(
  'Skipped',
  <>
    <circle cx="8" cy="8" r="7" />
    <path d="M3 13 L13 3" />
  </>,
);

// Bookshelf item types (book, paper, course). The drawings live in public/ui/item-type-icons.js so
// global search results (public/ui/site-search.js) draw the same marks.
export const BookIcon = icon('Book', <path d={ITEM_TYPE_PATHS.book} />, ITEM_TYPE_VIEWBOX);
export const PaperIcon = icon('Paper', <path d={ITEM_TYPE_PATHS.paper} />, ITEM_TYPE_VIEWBOX);
export const CourseIcon = icon('Course', <path d={ITEM_TYPE_PATHS.course} />, ITEM_TYPE_VIEWBOX);

// Napkin math (docs/napkin/spec.md, "Icons"): system components and kinds of answer, redrawn
// from the prototype's 24px set.
export const DatabaseIcon = icon(
  'Database',
  <>
    <ellipse cx="8" cy="3.5" rx="5" ry="1.75" />
    <path d="M3 3.5 V12.5 A5 1.75 0 0 0 13 12.5 V3.5 M3 8 A5 1.75 0 0 0 13 8" />
  </>,
);
// A memory stick with a bolt.
export const CacheIcon = icon(
  'Cache',
  <>
    <rect x="1.5" y="4.5" width="13" height="6" />
    <path d="M3.5 10.5 V12.5 M6.5 10.5 V12.5 M9.5 10.5 V12.5 M12.5 10.5 V12.5 M8.8 5.8 L7 7.9 H9 L7.2 9.9" />
  </>,
);
export const ServerIcon = icon(
  'Server',
  <>
    <rect x="2.5" y="2.5" width="11" height="4" />
    <rect x="2.5" y="9.5" width="11" height="4" />
    <path d="M4.5 4.5 H6 M8.5 4.5 H11.5 M4.5 11.5 H6 M8.5 11.5 H11.5" />
  </>,
);
export const CpuIcon = icon(
  'Cpu',
  <>
    <rect x="4.5" y="4.5" width="7" height="7" />
    <rect x="6.5" y="6.5" width="3" height="3" />
    <path d="M6.5 2 V4.5 M9.5 2 V4.5 M6.5 11.5 V14 M9.5 11.5 V14 M2 6.5 H4.5 M2 9.5 H4.5 M11.5 6.5 H14 M11.5 9.5 H14" />
  </>,
);
export const QueueIcon = icon(
  'Queue',
  <>
    <rect x="1.5" y="2.5" width="9" height="3" />
    <rect x="3.5" y="6.5" width="9" height="3" />
    <rect x="5.5" y="10.5" width="9" height="3" />
  </>,
);
// A pulse line.
export const RateIcon = icon('Rate', <path d="M1.5 8.5 H4.5 L6 4 L9 12.5 L10.5 7.5 H14.5" />);
export const GlobeIcon = icon(
  'Globe',
  <>
    <circle cx="8" cy="8" r="6" />
    <ellipse cx="8" cy="8" rx="2.5" ry="6" />
    <path d="M2 8 H14" />
  </>,
);
export const UsersIcon = icon(
  'Users',
  <>
    <circle cx="6" cy="5.5" r="2" />
    <path d="M2.5 13 C2.8 10.8 4.2 9.5 6 9.5 S9.2 10.8 9.5 13" />
    <circle cx="11.5" cy="6" r="1.5" />
    <path d="M10.7 9.6 C12.3 9.4 13.4 10.5 13.7 12.5" />
  </>,
);
// Signal arcs over a mast.
export const ConnectionIcon = icon(
  'Connection',
  <>
    <path d="M3 7.5 A7 7 0 0 1 13 7.5 M5 9.5 A4.2 4.2 0 0 1 11 9.5 M8 12 V14.5" />
    <circle cx="8" cy="11.5" r="0.5" />
  </>,
);
// Opposing arrows: traffic both ways on a link.
export const WireIcon = icon('Wire', <path d="M2 5.5 H13.5 L11 3 M14 10.5 H2.5 L5 13" />);
// A number sign (#).
export const IdIcon = icon('Id', <path d="M6.5 2.5 L5 13.5 M11 2.5 L9.5 13.5 M2.5 6 H13.5 M2 10 H13" />);
// Stacked layers.
export const SizeIcon = icon('Size', <path d="M8 2 L14 5.5 L8 9 L2 5.5 Z M2 8.5 L8 12 L14 8.5 M2 11 L8 14.5 L14 11" />);
// A fork: one path splitting into two choices.
export const DecisionIcon = icon(
  'Decision',
  <path d="M8 14.5 V9.5 L4 5.5 V2 M8 9.5 L12 5.5 V2 M2.5 3.5 L4 2 L5.5 3.5 M10.5 3.5 L12 2 L13.5 3.5" />,
);
export const PenIcon = icon(
  'Pen',
  <path d="M2.5 13.5 L3.3 10.3 L10.7 2.9 L13.1 5.3 L5.7 12.7 Z M9.2 4.4 L11.6 6.8 M8.5 13.5 H13.5" />,
);
