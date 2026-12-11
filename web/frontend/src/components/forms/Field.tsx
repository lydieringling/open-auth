import { useRef, useState } from 'react';
import VisibilityOutlined from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffOutlined from '@mui/icons-material/VisibilityOffOutlined';
import IconButton from '@mui/material/IconButton';
import InputAdornment from '@mui/material/InputAdornment';
import { inputLabelClasses } from '@mui/material/InputLabel';
import { outlinedInputClasses } from '@mui/material/OutlinedInput';
import TextField, { type TextFieldProps } from '@mui/material/TextField';
import { styled } from '@mui/material/styles';
import { mergeSlotProps } from '@mui/material/utils';
import { useTranslation } from 'react-i18next';

const minNewPasswordLength = 15;
const maxNewPasswordLength = 128;
type FieldProps = Omit<TextFieldProps<'outlined'>, 'variant' | 'label'> & { label: string };

const LabeledField = styled(TextField)({
  [`& .${inputLabelClasses.root}.${inputLabelClasses.shrink}, & .${inputLabelClasses.root}.${inputLabelClasses.focused}`]: {
    position: 'static',
    transform: 'none',
    maxWidth: '100%',
    pointerEvents: 'auto',
  },
  [`& .${outlinedInputClasses.root}`]: { marginTop: 0 },
  '& input[type="password"]::-ms-reveal': { display: 'none' },
  '&[data-empty-picker] input:not(:focus)::-webkit-datetime-edit': { color: 'transparent' },
  '@supports not selector(::-webkit-datetime-edit)': {
    '&[data-empty-picker] input:not(:focus)': { color: 'transparent' },
  },
});

export default function Field({ label, type, onChange, onBlur, slotProps, ...props }: FieldProps) {
  const picker = type === 'datetime-local' || type === 'date' || type === 'time';
  const [hasValue, setHasValue] = useState(Boolean(props.defaultValue));
  const emptyPicker = picker && !(props.value ?? hasValue);

  return (
    <LabeledField
      fullWidth
      {...props}
      variant="outlined"
      label={label}
      type={type}
      data-empty-picker={emptyPicker || undefined}
      onChange={picker ? (event) => { setHasValue(Boolean(event.target.value)); onChange?.(event); } : onChange}
      onBlur={picker ? (event) => { setHasValue(Boolean(event.target.value)); onBlur?.(event); } : onBlur}
      slotProps={{
        ...slotProps,
        inputLabel: mergeSlotProps(slotProps?.inputLabel, { shrink: true }),
        input: mergeSlotProps(slotProps?.input, { notched: false }),
      }}
    />
  );
}

export function PasswordField({ fresh, slotProps, onChange, ...props }: FieldProps & { fresh?: boolean }) {
  const { t } = useTranslation('auth');
  const [visible, setVisible] = useState(false);
  const hint = t('credentials.passwordLength', { min: minNewPasswordLength, max: maxNewPasswordLength });
  return (
    <Field
      required
      type={visible ? 'text' : 'password'}
      placeholder="••••••"
      autoComplete={fresh ? 'new-password' : 'current-password'}
      helperText={fresh ? hint : undefined}
      onChange={(event) => {
        if (fresh) {
          const length = Array.from(event.target.value).length;
          event.target.setCustomValidity(length && (length < minNewPasswordLength || length > maxNewPasswordLength) ? hint : '');
        }
        onChange?.(event);
      }}
      slotProps={{ ...slotProps,
        htmlInput: mergeSlotProps(slotProps?.htmlInput, { spellCheck: false, autoCapitalize: 'off' }),
        input: mergeSlotProps(slotProps?.input, { endAdornment: <InputAdornment position="end">
          <IconButton size="small" type="button" edge="end" aria-label={t(visible ? 'credentials.hidePassword' : 'credentials.showPassword')}
            sx={{ border: 0, '&:not(:hover):not(:active)': { bgcolor: 'transparent' } }}
            onClick={() => setVisible((shown) => !shown)}>
            {visible ? <VisibilityOffOutlined fontSize="small" /> : <VisibilityOutlined fontSize="small" />}
          </IconButton>
        </InputAdornment> }),
      }}
      {...props}
    />
  );
}

export function NewPasswordFields({ name }: { name: string }) {
  const { t } = useTranslation('auth');
  const first = useRef<HTMLInputElement>(null);
  const second = useRef<HTMLInputElement>(null);
  function validate() {
    const confirmation = second.current;
    if (confirmation) confirmation.setCustomValidity(confirmation.value && confirmation.value !== first.current?.value
      ? t('credentials.passwordMismatch') : '');
  }
  return <>
    <PasswordField label={t('credentials.fields.newPassword')} name={name} fresh inputRef={first} onChange={validate} />
    <PasswordField label={t('credentials.fields.confirmPassword')} name={name + '_confirmation'} autoComplete="new-password"
      inputRef={second} onChange={validate} />
  </>;
}
