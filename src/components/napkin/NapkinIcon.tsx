import {
  CacheIcon,
  ClockIcon,
  ConnectionIcon,
  CpuIcon,
  DatabaseIcon,
  DecisionIcon,
  GlobeIcon,
  IdIcon,
  MicIcon,
  PenIcon,
  QueueIcon,
  RateIcon,
  ServerIcon,
  SizeIcon,
  UsersIcon,
  WireIcon,
  type IconProps,
} from '../ui/icons';
import type { JSX } from 'react';
import type { NapkinIconName } from '../../lib/napkin/visuals';

const ICONS = {
  database: DatabaseIcon,
  cache: CacheIcon,
  server: ServerIcon,
  cpu: CpuIcon,
  queue: QueueIcon,
  clock: ClockIcon,
  rate: RateIcon,
  globe: GlobeIcon,
  users: UsersIcon,
  connection: ConnectionIcon,
  wire: WireIcon,
  id: IdIcon,
  size: SizeIcon,
  decision: DecisionIcon,
  pen: PenIcon,
  mic: MicIcon,
} satisfies Record<NapkinIconName, (props: IconProps) => JSX.Element>;

// NapkinIcon: the line icon a visual object names (decorative, like every icon).
export function NapkinIcon({ name, ...props }: IconProps & { name: NapkinIconName }) {
  const Icon = ICONS[name];
  return <Icon {...props} />;
}
