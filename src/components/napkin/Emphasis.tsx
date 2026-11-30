import { emphasis } from '../../lib/napkin/play';
import { cn } from '../../lib/utils';

// Emphasis: engine text with its **…** marks drawn as <strong>. The text is rendered as React text
// nodes, never as HTML, so a prompt cannot inject markup.
export function Emphasis({ text, strongClassName }: { text: string; strongClassName?: string }) {
  return (
    <>
      {emphasis(text).map((segment, i) =>
        segment.strong ? (
          <strong key={i} className={cn('font-mono font-medium', strongClassName)}>
            {segment.text}
          </strong>
        ) : (
          <span key={i}>{segment.text}</span>
        ),
      )}
    </>
  );
}
