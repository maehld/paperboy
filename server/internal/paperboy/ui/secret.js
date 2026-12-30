// Secret fields switch between Unset, an Env reference and a plain literal
// value (ADR 0285). Without JavaScript the server reads the same controls.
(() => {
  'use strict';

  function wire(root) {
    if (!root || root.dataset.secretWired === '1') return;
    root.dataset.secretWired = '1';
    const kind = root.querySelector('.secret-kind');
    if (!kind) return;
    const syncMode = () => {
      root.dataset.mode = kind.value;
    };
    kind.addEventListener('change', syncMode);
    syncMode();
  }

  function wireAll() {
    for (const root of document.querySelectorAll('[data-secret-field]')) {
      wire(root);
    }
  }

  window.pbSecretField = { wire, wireAll };
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', wireAll);
  } else {
    wireAll();
  }
})();
