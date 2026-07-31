import { describe, expect, it } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { renderWithProviders } from '../../../tests/render';
import { Calculator } from './Calculator';

/** The panel is one live region; its accessible name is what it displays. */
function display() {
  return screen.getByRole('status');
}

function key(name: string) {
  return screen.getByRole('button', { name });
}

async function typeExpression(user: ReturnType<typeof userEvent.setup>, keys: string[]) {
  await user.click(key('Clear'));
  for (const k of keys) await user.click(key(k));
}

describe('Calculator', () => {
  it('builds an expression from key presses', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['1', 'Add', '2']);

    expect(display()).toHaveAttribute('aria-label', '1+2');
  });

  it('shows operators the way the keys are labelled, not the way they are sent', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['4', 'Multiply', '2', 'Divide', '2']);

    // The service receives 4*2/2; the panel shows the printed symbols.
    expect(display()).toHaveAttribute('aria-label', '4×2÷2');
  });

  it('computes on the server and shows the result', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['1', 'Add', '2']);
    await user.click(key('Equals'));

    await waitFor(() => expect(display()).toHaveAttribute('aria-label', '3'));
  });

  // √ is a command, not a character: it wraps everything entered so far and
  // submits, with no Equals afterwards.
  it('applies the square root immediately to the whole expression', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['9']);
    await user.click(key('Square root of the whole expression'));

    await waitFor(() => expect(display()).toHaveAttribute('aria-label', '3'));
  });

  it('does nothing when the square root is pressed with nothing entered', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await user.click(key('Clear'));
    await user.click(key('Square root of the whole expression'));

    expect(display()).toHaveAttribute('aria-label', 'empty');
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('clears and backspaces', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['1', '2', '3']);
    await user.click(key('Backspace'));
    expect(display()).toHaveAttribute('aria-label', '12');

    await user.click(key('Clear'));
    expect(display()).toHaveAttribute('aria-label', 'empty');
  });

  it('reports division by zero as the service describes it', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['1', 'Divide', '0']);
    await user.click(key('Equals'));

    expect(await screen.findByRole('alert')).toHaveTextContent(/division by zero/i);
  });

  it('reports a malformed expression', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['1', 'Add']);
    await user.click(key('Equals'));

    expect(await screen.findByRole('alert')).toHaveTextContent(/malformed/i);
  });

  // The frontend never evaluates, so mock mode can only replay recorded
  // answers. An unrecorded expression must say so rather than invent one.
  it('says so when local mode has no recorded answer', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['7', 'Add', '7']);
    await user.click(key('Equals'));

    expect(await screen.findByRole('alert')).toHaveTextContent(/no recorded response/i);
  });

  it('leaves the expression untouched when the service rejects it', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['1', 'Divide', '0']);
    await user.click(key('Equals'));
    await screen.findByRole('alert');

    expect(display()).toHaveAttribute('aria-label', '1÷0');
  });

  it('accepts input from a physical keyboard', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await user.click(key('Clear'));
    await user.keyboard('1+2');
    expect(display()).toHaveAttribute('aria-label', '1+2');

    await user.keyboard('{Enter}');
    await waitFor(() => expect(display()).toHaveAttribute('aria-label', '3'));
  });

  it('shows the expression behind a result on the secondary line', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Calculator />);

    await typeExpression(user, ['1', 'Add', '2']);
    await user.click(key('Equals'));

    await waitFor(() => expect(display()).toHaveAttribute('aria-label', '3'));
    expect(screen.getByText('1+2 =')).toBeInTheDocument();
  });
});
