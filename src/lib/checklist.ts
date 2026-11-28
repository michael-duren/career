export function checklist(body: string) {
  let fence = '';
  let section = '';
  return body.split('\n').flatMap((line, index) => {
    const marker = /^\s{0,3}(`{3,}|~{3,})/.exec(line)?.[1];
    if (marker) {
      if (!fence) fence = marker;
      else if (marker.startsWith(fence.charAt(0)) && marker.length >= fence.length) fence = '';
      return [];
    }
    if (fence) return [];
    const heading = /^##\s+(.+?)\s*$/.exec(line)?.[1];
    if (heading !== undefined) section = heading.toLowerCase();
    const match = /^\s*(?:[-*+]|\d+[.)])\s+\[([ xX])\]\s+(.*)$/.exec(line);
    const box = match?.at(1);
    const label = match?.at(2);
    return box !== undefined && label !== undefined
      ? [{ index, checked: box.toLowerCase() === 'x', label: label.trim(), section }]
      : [];
  });
}
export function toggleTask(body: string, index: number, checked: boolean) {
  if (!checklist(body).some(task => task.index === index))
    throw new Error('Checklist item changed. Reload and try again.');
  return body
    .split('\n')
    .map((line, at) => (at === index ? line.replace(/\[[ xX]\]/, checked ? '[x]' : '[ ]') : line))
    .join('\n');
}
