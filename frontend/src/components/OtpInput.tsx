import { useEffect, useRef } from "react";
import type { ChangeEvent, ClipboardEvent, FocusEvent, KeyboardEvent } from "react";

const LENGTH = 6;

interface OtpInputProps {
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  invalid?: boolean;
  autoFocus?: boolean;
}

export function OtpInput({
  value,
  onChange,
  disabled = false,
  invalid = false,
  autoFocus = false,
}: OtpInputProps) {
  const inputsRef = useRef<Array<HTMLInputElement | null>>([]);
  const digits = value.replace(/\D/g, "").slice(0, LENGTH);
  // Fuente de verdad síncrona: el foco se mueve antes de que React re-renderice.
  const digitsRef = useRef(digits);
  digitsRef.current = digits;

  useEffect(() => {
    if (autoFocus) inputsRef.current[0]?.focus();
  }, [autoFocus]);

  const focusAt = (index: number) => {
    const target = inputsRef.current[Math.max(0, Math.min(LENGTH - 1, index))];
    target?.focus();
    target?.select();
  };

  const commit = (next: string, focusIndex: number) => {
    digitsRef.current = next;
    onChange(next);
    focusAt(focusIndex);
  };

  const handleChange = (index: number, event: ChangeEvent<HTMLInputElement>) => {
    const incoming = event.target.value.replace(/\D/g, "");
    const current = digitsRef.current;
    if (!incoming) {
      commit(current.slice(0, index) + current.slice(index + 1), index);
      return;
    }
    const next = (current.slice(0, index) + incoming + current.slice(index + 1)).slice(0, LENGTH);
    commit(next, incoming.length > 1 ? next.length - 1 : index + 1);
  };

  const handleKeyDown = (index: number, event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Backspace") {
      event.preventDefault();
      const current = digitsRef.current;
      if (current[index]) {
        commit(current.slice(0, index) + current.slice(index + 1), index);
      } else if (index > 0) {
        commit(current.slice(0, index - 1), index - 1);
      }
      return;
    }
    if (event.key === "ArrowLeft") {
      event.preventDefault();
      focusAt(index - 1);
    } else if (event.key === "ArrowRight") {
      event.preventDefault();
      focusAt(index + 1);
    }
  };

  const handlePaste = (index: number, event: ClipboardEvent<HTMLInputElement>) => {
    event.preventDefault();
    const pasted = event.clipboardData.getData("text").replace(/\D/g, "").slice(0, LENGTH);
    if (!pasted) return;
    const current = digitsRef.current;
    const start = pasted.length >= LENGTH ? 0 : Math.min(index, current.length);
    const next = (current.slice(0, start) + pasted).slice(0, LENGTH);
    commit(next, Math.min(next.length, LENGTH - 1));
  };

  const handleFocus = (index: number, event: FocusEvent<HTMLInputElement>) => {
    if (index > digitsRef.current.length) {
      focusAt(digitsRef.current.length);
      return;
    }
    event.currentTarget.select();
  };

  return (
    <div
      role="group"
      aria-label="Código de verificación de 6 dígitos"
      className="flex items-center justify-center gap-2 sm:gap-2.5"
    >
      {Array.from({ length: LENGTH }, (_, index) => (
        <input
          key={index}
          ref={(element) => {
            inputsRef.current[index] = element;
          }}
          value={digits[index] ?? ""}
          onChange={(event) => handleChange(index, event)}
          onKeyDown={(event) => handleKeyDown(index, event)}
          onPaste={(event) => handlePaste(index, event)}
          onFocus={(event) => handleFocus(index, event)}
          type="text"
          inputMode="numeric"
          pattern="[0-9]*"
          autoComplete={index === 0 ? "one-time-code" : "off"}
          maxLength={1}
          disabled={disabled}
          aria-label={`Dígito ${index + 1} de ${LENGTH}`}
          aria-invalid={invalid}
          className={`h-12 w-11 rounded-xl border bg-white text-center text-xl font-semibold text-zinc-900 outline-none transition disabled:cursor-not-allowed disabled:bg-zinc-50 disabled:text-zinc-400 sm:h-14 sm:w-12 ${
            invalid
              ? "border-red-300 focus:border-red-400 focus:ring-4 focus:ring-red-500/10"
              : "border-zinc-200 focus:border-zinc-400 focus:ring-4 focus:ring-zinc-900/5"
          }`}
        />
      ))}
    </div>
  );
}
