import { expect, test } from 'bun:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import i18n from '@/i18n';
import { LogPreview } from '@/features/logs/LogPreview';
import type { ErrorLogViewerState } from '@/features/logs/model/errorLogViewer';
import { Tabs } from '@/components/ui/Tabs';
import { Select } from '@/components/ui/Select';

const item = { name: 'example.log' };
const renderPreview = (state: ErrorLogViewerState) =>
  renderToStaticMarkup(createElement(LogPreview, { state, onRetry: () => {} }));

test('log previews announce loading, errors and empty content and offer retry', () => {
  const loading = renderPreview({ status: 'loading', item });
  expect(loading).toContain('aria-busy="true"');
  expect(loading).toContain(i18n.t('logs.loading'));
  const failed = renderPreview({ status: 'error', item, message: 'Offline' });
  expect(failed).toContain('role="alert">Offline');
  expect(failed).toContain(i18n.t('logs.retry'));
  expect(failed).not.toContain('aria-busy="true"');
  expect(renderPreview({ status: 'ready', item, text: '' })).toContain(
    i18n.t('logs.error_log_empty_content')
  );
  expect(renderPreview({ status: 'closed' })).toBe('');
});

test('diagnostics are keyboard reachable and rendered as text', () => {
  const ready = renderPreview({ status: 'ready', item, text: '<sample>' });
  expect(ready).toMatch(/<pre [^>]*tabindex="0"/i);
  expect(ready).toContain('&lt;sample&gt;');
  expect(ready).not.toContain('role="alert"');
});

test('source control advertises a collapsed listbox', () => {
  const markup = renderToStaticMarkup(
    createElement(Select, {
      ariaLabel: 'Source',
      value: 'logs',
      options: [{ value: 'logs', label: 'Logs' }],
      onChange: () => {},
    })
  );
  expect(markup).toContain('role="combobox"');
  expect(markup).toContain('aria-expanded="false"');
  expect(markup).toContain('aria-haspopup="listbox"');
});

test.each(['disabled', 'removed', 'enabled'])(
  'tabs keep one enabled tab stop for a %s selection',
  (value) => {
    const markup = renderToStaticMarkup(
      createElement(Tabs, {
        ariaLabel: 'Views',
        value,
        onChange: () => {},
        items: [
          { value: 'disabled', label: 'Disabled', disabled: true },
          { value: 'enabled', label: 'Enabled' },
          { value: 'other', label: 'Other' },
        ],
      })
    );
    expect(markup.match(/tabindex="0"/gi)).toHaveLength(1);
    expect(markup).toMatch(/tabindex="0"[^>]*><span>Enabled/i);
    expect(markup.match(/aria-selected="true"/g) ?? []).toHaveLength(value === 'enabled' ? 1 : 0);
  }
);
