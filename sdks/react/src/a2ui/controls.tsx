// The controls the basic catalog draws in Stream's look: a button, a check mark, a text input
// and the line under a field that says what is wrong with it. Their classes are those
// `30-generative-ui.css` styles, which the A2UI scope themes.
import { type ComponentProps, type HTMLAttributes, type ReactNode, useId } from "react";

import { cx } from "../internal/utils.js";

export type UIButtonProps = ComponentProps<"button"> & {
  appearance?: "solid" | "outline" | "ghost" | undefined;
  size?: "md" | "sm" | undefined;
  variant?: "primary" | "secondary" | undefined;
};

/** A button in Stream's look: its variant, appearance and size as classes. */
export const UIButton = ({ appearance, children, className, size, variant, ...props }: UIButtonProps) => (
  <button
    type="button"
    {...props}
    className={cx(
      "str-agents__ui-button",
      variant && `str-agents__ui-button--${variant}`,
      appearance && `str-agents__ui-button--${appearance}`,
      size && `str-agents__ui-button--size-${size}`,
      className,
    )}
  >
    <span className="str-agents__button__content">{children}</span>
  </button>
);

export type UICheckboxProps = HTMLAttributes<HTMLDivElement> & { checked?: boolean | undefined };

/** A check mark that only shows whether it is checked: the input it stands for is beside it. */
export const UICheckbox = ({ checked, className, ...props }: UICheckboxProps) => (
  <div {...props} className={cx("str-agents__ui-checkbox", checked && "str-agents__ui-checkbox--checked", className)} />
);

export type UIFieldErrorProps = ComponentProps<"div"> & { text?: ReactNode };

/** What is wrong with a field, under it. */
export const UIFieldError = ({ className, text, ...props }: UIFieldErrorProps) => (
  <div {...props} className={cx("str-agents__form-field-error", className)}>
    {text}
  </div>
);

export type UITextInputProps = Omit<ComponentProps<"input">, "className"> & {
  className?: string | undefined;
  /** Marks the input invalid. */
  error?: boolean | undefined;
  /** The label above the input. */
  label?: string | undefined;
};

/** A text input with its label above it, in an outlined box. */
export const UITextInput = ({ className, error = false, id: idProp, label, ...inputProps }: UITextInputProps) => {
  const autoId = useId();
  const id = idProp ?? autoId;
  return (
    <div
      className={cx(
        "str-agents__ui-text-input",
        error && "str-agents__ui-text-input--error",
        inputProps.disabled && "str-agents__ui-text-input--disabled",
        className,
      )}
    >
      {label ? (
        <label className="str-agents__ui-text-input__label" htmlFor={id}>
          {label}
        </label>
      ) : null}
      <div className="str-agents__ui-text-input__wrapper str-agents__ui-text-input__wrapper--outline">
        <div className="str-agents__ui-text-input__control-row">
          <input aria-invalid={error} className="str-agents__ui-text-input__input" id={id} {...inputProps} />
        </div>
      </div>
    </div>
  );
};
