import { useEffect, useRef, useState, useSyncExternalStore, type CSSProperties } from 'react';
import { cssUrl, monogram, resolveUrl } from '../../lib/ui';
import { cn } from '../../lib/utils';

type LogoState = 'monogram' | 'loading' | 'logo' | 'failed';

// The document base URI never changes, so there is nothing to subscribe to.
const subscribeNever = () => () => undefined;
const clientBaseURI = () => document.baseURI;
const serverBaseURI = () => undefined;

// LogoSpot: a 36-40px square with the company logo painted in single-color ink (a CSS mask
// over --ink), or a two-letter monogram while it loads, without a usable src, or when it
// fails. The mask needs a same-origin or CORS-enabled src. data-logo-state tells which one
// is shown. Decorative by default (the name is usually next to it); pass labelled to expose
// "<name> logo" to screen readers. lazy waits until the spot is near the viewport before
// fetching, for long lists.
export function LogoSpot({
  name,
  src,
  size = 36,
  labelled = false,
  lazy = false,
  className,
}: {
  name: string;
  src?: string;
  size?: 36 | 38 | 40;
  labelled?: boolean;
  lazy?: boolean;
  className?: string;
}) {
  // Absolute, so the probe and the CSS mask (which resolves against the stylesheet) agree.
  // A malformed src resolves to undefined and shows the monogram. The base URI is undefined on
  // the server and while hydrating, so the server render and the first client render match
  // (both show the monogram).
  const baseURI = useSyncExternalStore(subscribeNever, clientBaseURI, serverBaseURI);
  const [result, setResult] = useState<{ url: string; ok: boolean }>();
  const spot = useRef<HTMLSpanElement>(null);
  const [near, setNear] = useState(!lazy);
  useEffect(() => {
    if (near || !src) return;
    const element = spot.current;
    if (!element || typeof IntersectionObserver === 'undefined') {
      setNear(true);
      return;
    }
    const observer = new IntersectionObserver(
      entries => {
        if (entries.some(entry => entry.isIntersecting)) {
          setNear(true);
          observer.disconnect();
        }
      },
      { rootMargin: '200px' },
    );
    observer.observe(element);
    return () => {
      observer.disconnect();
    };
  }, [near, src]);
  const url = src && near && baseURI !== undefined ? resolveUrl(src, baseURI) : undefined;

  useEffect(() => {
    if (!url) return;
    let live = true;
    // Probe in CORS mode like the CSS mask does, so a logo the mask cannot use (cross-origin
    // without CORS headers) fails here too and the monogram stays.
    const image = new Image();
    image.crossOrigin = 'anonymous';
    image.onload = () => {
      if (live) setResult({ url, ok: true });
    };
    image.onerror = () => {
      if (live) setResult({ url, ok: false });
    };
    image.src = url;
    return () => {
      live = false;
    };
  }, [url]);

  // A lazy spot that has not been scrolled near yet shows the monogram (state "monogram").
  const state: LogoState = !url ? 'monogram' : result?.url !== url ? 'loading' : result.ok ? 'logo' : 'failed';
  const a11y = labelled ? { role: 'img', 'aria-label': `${name} logo` } : { 'aria-hidden': true as const };
  return (
    <span
      ref={spot}
      className={cn('ui-logo', className)}
      data-logo-state={state}
      style={{ '--ui-logo-size': `${String(size)}px` } as CSSProperties}
      {...a11y}
    >
      {state === 'logo' && url ? (
        <span className="ui-logo__mark" style={{ '--ui-logo-src': cssUrl(url) } as CSSProperties} />
      ) : (
        monogram(name)
      )}
    </span>
  );
}
