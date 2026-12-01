import { useEffect, useRef, useState } from 'react';
import { Button, buttonClassName } from '../ui';
import { MicIcon } from '../ui/icons';
import { dictate, loadDictationStatus } from '../../lib/napkin/api';
import {
  DICTATION_MAX_BYTES,
  DICTATION_MAX_MS,
  DICTATION_OFF,
  dictationClock,
  transcriptOutcome,
} from '../../lib/napkin/dictation';
import { useVoiceRecorder } from '../../lib/use-voice-recorder';
import { cn } from '../../lib/utils';

// Dictate on the design step (docs/napkin/spec.md, "Dictation"): records one clip of up to 3 minutes with
// the recorder Audio thoughts uses, sends it to the homelab transcriber and hands back the text. Disabled,
// with a dashed border, while the server has no transcription set up (and until it says it has).

type Status = 'checking' | 'on' | 'off';

/**
 * DictateButton: records a clip and passes its transcript to onTranscript, which says whether the answer took it;
 * failures go to onError. onActive reports whether a take is being recorded or transcribed.
 */
export function DictateButton({
  disabled,
  onTranscript,
  onError,
  onActive,
}: {
  /** The answer is sent or a request is running. */
  disabled: boolean;
  onTranscript: (text: string) => boolean;
  onError: (message: string) => void;
  onActive: (active: boolean) => void;
}) {
  const [status, setStatus] = useState<Status>('checking');
  const [transcribing, setTranscribing] = useState(false);
  const [said, setSaid] = useState('');
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    let live = true;
    loadDictationStatus()
      .then(on => {
        if (live) setStatus(on ? 'on' : 'off');
      })
      .catch(() => {
        if (live) setStatus('off');
      });
    return () => {
      live = false;
      mounted.current = false;
    };
  }, []);

  const recorder = useVoiceRecorder({
    maxMs: DICTATION_MAX_MS,
    maxBytes: DICTATION_MAX_BYTES,
    unavailableMessage: 'Recording is unavailable in this browser. Type your answer instead.',
    interruptedMessage: 'Recording was interrupted. Try again, or type your answer.',
    onTake: ({ audio }) => {
      // Leaving the step stops a live take; nothing is left to put the text in, so it is not sent.
      if (!mounted.current) return;
      if (!audio.size) {
        onError('No audio was captured. Try again, or type your answer.');
        return;
      }
      setTranscribing(true);
      setSaid('Transcribing');
      dictate(audio)
        .then(text => {
          if (!mounted.current) return;
          const { announce, error } = transcriptOutcome(text, onTranscript);
          setSaid(announce);
          if (error) onError(error);
        })
        .catch((e: unknown) => {
          if (!mounted.current) return;
          onError(e instanceof Error ? e.message : 'Dictation failed. Try again, or type your answer.');
          setSaid('');
        })
        .finally(() => {
          if (mounted.current) setTranscribing(false);
        });
    },
    onError,
  });
  // The step holds Done and Show answer while a take is under way, so its text can't be sent without it.
  const active = recorder.starting || recorder.recording || transcribing;
  useEffect(() => {
    onActive(active);
  }, [active, onActive]);

  if (status !== 'on') {
    return (
      <button type="button" disabled title={DICTATION_OFF} className={cn(buttonClassName(), 'border-dashed')}>
        <MicIcon size={16} />
        Dictate
      </button>
    );
  }
  const live = (
    <span className="ui-sr-only" role="status">
      {recorder.recording ? 'Recording' : said}
    </span>
  );
  if (recorder.recording) {
    return (
      <>
        <Button onClick={recorder.stop} className="tabular-nums">
          <span aria-hidden="true" className="size-2 rounded-full bg-accent motion-safe:animate-pulse" />
          Stop · {dictationClock(recorder.elapsed)}
        </Button>
        {live}
      </>
    );
  }
  return (
    <>
      <Button
        disabled={disabled || recorder.starting || transcribing}
        aria-busy={transcribing || undefined}
        onClick={() => {
          onError('');
          void recorder.start();
        }}
      >
        <MicIcon size={16} />
        {transcribing ? 'Transcribing…' : recorder.starting ? 'Opening mic…' : 'Dictate'}
      </Button>
      {live}
    </>
  );
}
