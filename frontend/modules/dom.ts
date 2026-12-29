// Доступ к элементам разметки.
//
// document.getElementById возвращает HTMLElement | null, и под strict каждое
// обращение пришлось бы сопровождать проверкой — сотни проверок ради случая,
// которого в собранном приложении быть не может: разметка статическая и лежит
// в том же репозитории. Поэтому проверка делается один раз здесь и один раз
// падает с внятным сообщением, если id в index.html переименовали, а код
// забыли поправить.

/**
 * Возвращает элемент по id. Бросает, если элемента нет: отсутствующий id — это
 * рассинхронизация кода и разметки, а не ситуация, которую можно обработать.
 */
export function el<T extends HTMLElement = HTMLElement>(id: string): T {
  const node = document.getElementById(id);
  if (node === null) {
    throw new Error(`element #${id} is missing from index.html`);
  }
  return node as T;
}

/**
 * Возвращает элемент по id или null. Для узлов, которых в некоторых состояниях
 * интерфейса действительно нет.
 */
export function optionalEl<T extends HTMLElement = HTMLElement>(id: string): T | null {
  return document.getElementById(id) as T | null;
}

/** То же, что el, но по CSS-селектору. */
export function query<T extends HTMLElement = HTMLElement>(selector: string): T {
  const node = document.querySelector<T>(selector);
  if (node === null) {
    throw new Error(`no element matches ${selector} in index.html`);
  }
  return node;
}
export function setText(id: string, value: string): void {
  const node = optionalEl(id);
  if (node) node.textContent = value;
}

export function setTitle(id: string, value: string): void {
  const node = optionalEl(id);
  if (node) node.title = value;
}

export function setPlaceholder(id: string, value: string): void {
  const node = optionalEl<HTMLInputElement | HTMLTextAreaElement>(id);
  if (node) node.placeholder = value;
}

export function setAria(id: string, value: string): void {
  const node = optionalEl(id);
  if (node) node.setAttribute('aria-label', value);
}

export function setLabel(id: string, value: string): void {
  const node = optionalEl(id);
  if (!node) return;
  node.title = value;
  node.setAttribute('aria-label', value);
}

export function setFieldLabel(id: string, value: string): void {
  const node = optionalEl<HTMLInputElement | HTMLTextAreaElement>(id);
  if (!node) return;
  node.placeholder = value;
  node.setAttribute('aria-label', value);
}

/**
 * Экранирует спецсимволы HTML для защиты от XSS при вставке в innerHTML.
 */
export function escapeHtml(str: unknown): string {
  return String(str ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

const customSelectSyncMap = new WeakMap<HTMLSelectElement, () => void>();
let customSelectDocListenerBound = false;

function closeAllCustomSelects(except?: HTMLElement): void {
  document.querySelectorAll<HTMLElement>('.custom-select-wrapper.open').forEach((w) => {
    if (w === except) return;
    w.classList.remove('open');
    const trig = w.querySelector<HTMLElement>('.custom-select-trigger');
    if (trig) trig.setAttribute('aria-expanded', 'false');
  });
}

function ensureCustomSelectDocListener(): void {
  if (customSelectDocListenerBound) return;
  customSelectDocListenerBound = true;
  document.addEventListener('click', () => {
    closeAllCustomSelects();
  });
}

/**
 * Синхронизирует подпись и список опций кастомного дропдауна с нативным <select>.
 */
export function syncCustomSelectLabels(selectId: string): boolean {
  const select = optionalEl<HTMLSelectElement>(selectId);
  if (!select) return false;

  const syncFn = customSelectSyncMap.get(select);
  if (syncFn) {
    syncFn();
    return true;
  }

  const wrapper = select.nextElementSibling;
  if (!wrapper || !wrapper.classList.contains('custom-select-wrapper')) return false;

  const trigger = wrapper.querySelector('.custom-select-trigger');
  const selectedOption = select.options[select.selectedIndex];
  if (trigger && selectedOption) {
    trigger.textContent = selectedOption.textContent;
  }

  wrapper.querySelectorAll('.custom-select-option').forEach((optDiv, idx) => {
    const opt = select.options[idx];
    if (opt) optDiv.textContent = opt.textContent;
  });
  return true;
}

/**
 * Преобразует нативный <select> в стеклянный кастомный выпадающий список
 * для предотвращения артефактов прозрачности в WebView2.
 */
export function makeSelectCustom(selectId: string): void {
  const select = optionalEl<HTMLSelectElement>(selectId);
  if (!select) return;

  if (customSelectSyncMap.has(select)) {
    syncCustomSelectLabels(selectId);
    return;
  }

  ensureCustomSelectDocListener();

  const wrapper = document.createElement('div');
  wrapper.className = 'custom-select-wrapper';

  select.style.display = 'none';
  select.parentNode?.insertBefore(wrapper, select.nextSibling);

  const listboxId = `${selectId}-listbox`;

  const trigger = document.createElement('div');
  trigger.className = 'custom-select-trigger';
  trigger.setAttribute('role', 'combobox');
  trigger.tabIndex = 0;
  trigger.setAttribute('aria-haspopup', 'listbox');
  trigger.setAttribute('aria-expanded', 'false');
  trigger.setAttribute('aria-controls', listboxId);

  const syncTriggerAria = () => {
    const ariaLabel = select.getAttribute('aria-label');
    if (ariaLabel) {
      trigger.setAttribute('aria-label', ariaLabel);
    } else {
      const labelEl = document.querySelector<HTMLLabelElement>(`label[for="${selectId}"]`);
      if (labelEl?.id) {
        trigger.setAttribute('aria-labelledby', labelEl.id);
      } else if (labelEl?.textContent) {
        trigger.setAttribute('aria-label', labelEl.textContent.trim());
      }
    }
  };
  syncTriggerAria();
  wrapper.appendChild(trigger);

  const optionsContainer = document.createElement('div');
  optionsContainer.className = 'custom-select-options';
  optionsContainer.id = listboxId;
  optionsContainer.setAttribute('role', 'listbox');
  wrapper.appendChild(optionsContainer);

  const setOpen = (open: boolean) => {
    if (open) closeAllCustomSelects(wrapper);
    wrapper.classList.toggle('open', open);
    trigger.setAttribute('aria-expanded', open ? 'true' : 'false');
  };

  const syncSelectedState = () => {
    const selected = select.options[select.selectedIndex];
    trigger.textContent = selected ? selected.textContent : '';
    let activeId = '';
    Array.from(optionsContainer.children).forEach((child, idx) => {
      const opt = select.options[idx];
      const isSelected = Boolean(opt && opt.value === select.value);
      child.classList.toggle('selected', isSelected);
      child.setAttribute('aria-selected', isSelected ? 'true' : 'false');
      if (isSelected) activeId = child.id;
    });
    if (activeId) {
      trigger.setAttribute('aria-activedescendant', activeId);
    } else {
      trigger.removeAttribute('aria-activedescendant');
    }
  };

  const selectOptionByIndex = (idx: number, closeDropdown: boolean) => {
    const opt = select.options[idx];
    if (!opt) return;
    if (select.value !== opt.value) {
      select.value = opt.value;
      select.dispatchEvent(new Event('change'));
    }
    syncSelectedState();
    if (closeDropdown) setOpen(false);
  };

  const buildOptions = () => {
    optionsContainer.textContent = '';
    Array.from(select.options).forEach((opt, idx) => {
      const optDiv = document.createElement('div');
      optDiv.className = 'custom-select-option';
      optDiv.id = `${listboxId}-opt-${idx}`;
      optDiv.setAttribute('role', 'option');
      optDiv.dataset.value = opt.value;
      const isSelected = opt.value === select.value;
      if (isSelected) optDiv.classList.add('selected');
      optDiv.setAttribute('aria-selected', isSelected ? 'true' : 'false');
      optDiv.textContent = opt.textContent;
      optDiv.addEventListener('click', (e) => {
        e.stopPropagation();
        selectOptionByIndex(idx, true);
        trigger.focus();
      });
      optionsContainer.appendChild(optDiv);
    });
    syncSelectedState();
    syncTriggerAria();
  };

  buildOptions();
  customSelectSyncMap.set(select, buildOptions);

  trigger.addEventListener('click', (e) => {
    e.stopPropagation();
    setOpen(!wrapper.classList.contains('open'));
  });

  trigger.addEventListener('keydown', (e: KeyboardEvent) => {
    const isOpen = wrapper.classList.contains('open');
    const count = select.options.length;
    if (count === 0) return;

    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      setOpen(!isOpen);
    } else if (e.key === 'Escape') {
      if (isOpen) {
        e.preventDefault();
        setOpen(false);
        trigger.focus();
      }
    } else if (e.key === 'Tab') {
      if (isOpen) setOpen(false);
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (!isOpen) {
        setOpen(true);
      } else {
        const nextIdx = Math.min(count - 1, Math.max(0, select.selectedIndex + 1));
        selectOptionByIndex(nextIdx, false);
      }
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (!isOpen) {
        setOpen(true);
      } else {
        const prevIdx = Math.max(0, select.selectedIndex - 1);
        selectOptionByIndex(prevIdx, false);
      }
    } else if (e.key === 'Home' && isOpen) {
      e.preventDefault();
      selectOptionByIndex(0, false);
    } else if (e.key === 'End' && isOpen) {
      e.preventDefault();
      selectOptionByIndex(count - 1, false);
    }
  });

  select.addEventListener('change', syncSelectedState);

  const observer = new MutationObserver(() => {
    buildOptions();
  });
  observer.observe(select, {
    childList: true,
    subtree: true,
    characterData: true,
    attributes: true,
    attributeFilter: ['aria-label'],
  });
}

