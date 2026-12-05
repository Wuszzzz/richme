'use strict';

// Dialogs may restore :focus-visible to their opener after a pointer click.
// Track the actual input method without blurring controls or hiding text focus.
(() => {
  const root = document.documentElement;
  const pointer = () => { root.dataset.inputModality = 'pointer'; };
  pointer();
  document.addEventListener('pointerdown', pointer, {capture: true, passive: true});
  document.addEventListener('mousedown', pointer, {capture: true, passive: true});
  document.addEventListener('keydown', event => {
    if (!['Shift', 'Control', 'Alt', 'Meta', 'CapsLock'].includes(event.key)) {
      root.dataset.inputModality = 'keyboard';
    }
  }, true);
})();
