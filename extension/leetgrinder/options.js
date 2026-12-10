(() => {
  'use strict';
  const lib = globalThis.LeetgrinderLib;
  const theme = globalThis.LeetgrinderTheme;
  const form = document.getElementById('options');
  const originInput = document.getElementById('origin');
  const tokenInput = document.getElementById('token');
  const status = document.getElementById('status');

  function show(message, error = false) {
    status.textContent = message;
    status.className = error ? 'error' : '';
  }

  const themeSelect = document.getElementById('theme');
  const tokens = document.createElement('style');
  tokens.textContent = theme.tokenCSS(':root');
  document.head.append(tokens);
  themeSelect.append(...theme.THEMES.map(t => new Option(t.label, t.id)));
  const showTheme = value => {
    const id = theme.validTheme(value);
    document.documentElement.dataset.theme = themeSelect.value = id;
  };
  showTheme(theme.DEFAULT_THEME);

  ext.storage.local.get(['origin', 'token', 'theme']).then(
    ({ origin, token, theme: stored }) => {
      if (origin) originInput.value = origin;
      if (token) tokenInput.value = token;
      showTheme(stored);
    },
    () => show('Could not read the saved settings.', true),
  );

  // Saved on change: problem pages and the popup follow it at once.
  themeSelect.addEventListener('change', () => {
    showTheme(themeSelect.value);
    ext.storage.local.set({ theme: themeSelect.value }).catch(() => show('The theme could not be saved.', true));
  });

  // Timer settings are saved on change when valid; problem pages follow them at once.
  const timerStatus = document.getElementById('timerStatus');
  const interviewPlan = document.getElementById('interviewPlan');
  const showPlan = minutes => {
    const plan = lib.planPhases(minutes * 60000);
    interviewPlan.textContent = `Default length; you can change it when you start. Phases: ${lib.INTERVIEW_PHASES.map((p, i) => `${p.label} ${plan[i] / 60000}`).join(', ')} min.`;
  };
  const timerInputs = Object.keys(lib.SETTINGS).map(name => document.getElementById(name));
  const showSettings = stored => {
    const values = lib.cleanSettings(stored);
    for (const input of timerInputs) input.value = String(values[input.id]);
    showPlan(values.interviewMinutes);
  };
  showSettings({});
  ext.storage.local.get(Object.keys(lib.SETTINGS)).then(showSettings, () => {
    timerStatus.textContent = 'Could not read the timer settings.';
    timerStatus.className = 'error';
  });
  for (const input of timerInputs) {
    input.addEventListener('change', () => {
      const range = lib.SETTINGS[input.id];
      const value = lib.validSetting(input.id, input.value);
      input.setAttribute('aria-invalid', String(value === null));
      if (value === null) {
        timerStatus.textContent = `Enter a whole number from ${range.min} to ${range.max}. Not saved.`;
        timerStatus.className = 'error';
        return;
      }
      if (input.id === 'interviewMinutes') showPlan(value);
      ext.storage.local.set({ [input.id]: value }).then(
        () => {
          timerStatus.textContent = 'Saved.';
          timerStatus.className = '';
        },
        () => {
          timerStatus.textContent = 'The setting could not be saved.';
          timerStatus.className = 'error';
        },
      );
    });
  }
  document.getElementById('timers').addEventListener('submit', event => event.preventDefault());

  form.addEventListener('submit', event => {
    event.preventDefault();
    const origin = lib.normalizeOrigin(originInput.value);
    const token = tokenInput.value.trim();
    if (!origin) return show('Enter an https:// origin, or http://localhost for development.', true);
    if (!lib.validToken(token)) return show('Paste the full token from the app. It starts with lg_.', true);
    // Firefox only allows permission prompts synchronously inside the click
    // handler, so request before any other await.
    const pattern = lib.originPattern(origin);
    ext.permissions.request({ origins: [pattern] }).then(
      async granted => {
        if (!granted) return show('Access to the app origin is required to log attempts.', true);
        const previous = (await ext.storage.local.get('origin')).origin;
        await ext.storage.local.set({ origin, token });
        originInput.value = origin;
        const previousOrigin = lib.normalizeOrigin(previous);
        if (previousOrigin && lib.originPattern(previousOrigin) !== pattern) {
          await ext.permissions.remove({ origins: [lib.originPattern(previousOrigin)] }).catch(() => {
            // Keeping access to the old origin is harmless; the new one is saved.
          });
        }
        show('Saved. Use Test connection to check the token.');
      },
      () => show('The browser refused the permission request.', true),
    );
  });

  document.getElementById('test').addEventListener('click', async () => {
    show('Testing…');
    const res = await ext.runtime.sendMessage({ type: 'test' }).catch(() => null);
    if (!res) return show("The extension's background worker did not answer.", true);
    if (res.ok && res.data && res.data.slug === 'two-sum') return show('Connected. The token works.');
    show(res.error || lib.describeStatus(res.status, ''), true);
  });
})();
