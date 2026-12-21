import { Field } from "@ark-ui/react/field";
import { PasswordInput } from "@ark-ui/react/password-input";
import { EyeIcon, EyeSlashIcon } from "./icons.tsx";
import type { ComponentProps } from "react";
import { Named } from "./Help.tsx";

type Props = Omit<ComponentProps<"input">, "ref"> & { label: string; help?: string; /** Behind a ?, where help is always there. */ tip?: string };

export function TextField({ label, help, tip, required, ...p }: Props) {
  return (
    <Field.Root>
      <Named help={tip} about={label}><Field.Label>{label}</Field.Label></Named>
      <Field.Input className="input" required={required} {...p} />
      {help && <Field.HelperText>{help}</Field.HelperText>}
    </Field.Root>
  );
}

export function PasswordField({ label, help, required, autoComplete, ...p }: Props & { autoComplete: "new-password" | "current-password" }) {
  return (
    <Field.Root>
      <PasswordInput.Root autoComplete={autoComplete}>
        <PasswordInput.Label>{label}</PasswordInput.Label>
        <PasswordInput.Control className="input">
          <PasswordInput.Input required={required} {...p} />
          <PasswordInput.VisibilityTrigger>
            <PasswordInput.Indicator fallback={<EyeIcon />}><EyeSlashIcon /></PasswordInput.Indicator>
          </PasswordInput.VisibilityTrigger>
        </PasswordInput.Control>
      </PasswordInput.Root>
      {help && <Field.HelperText>{help}</Field.HelperText>}
    </Field.Root>
  );
}
