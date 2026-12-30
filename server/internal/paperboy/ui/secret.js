// Secret fields switch between an ENV reference and a literal password
// (ADR 0267). An empty ENV selection unsets the key; Clear removes a stored
// literal on save. Without JavaScript the server reads the same controls.
(() => {
  'use strict';

  function wire(root) {
    if (!root || root.dataset.secretWired === '1') return;
    root.dataset.secretWired = '1';
    const kind = root.querySelector('.secret-kind');
    const value = root.querySelector('input[type=password]');
    const clear = root.querySelector('.secret-clear input');
    const syncMode = () => {
      root.dataset.mode = kind && kind.value === 'password' ? 'password' : 'env';
    };
    if (kind) {
      kind.addEventListener('change', syncMode);
      syncMode();
    }
    if (clear && value) {
      const basePlaceholder = value.dataset.placeholder || value.placeholder;
      const syncClear = () => {
        value.disabled = clear.checked;
        value.placeholder = clear.checked ? 'will be removed on save' : basePlaceholder;
      };
      clear.addEventListener('change', syncClear);
      value.addEventListener('input', () => {
        if (clear.checked && value.value !== '') {
          clear.checked = false;
          syncClear();
        }
      });
      syncClear();
    }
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
