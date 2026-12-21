import { createContext, useCallback, useContext, useState, type ReactNode } from "react";
import { Modal } from "./Modal";
import { dangerBtnCls, primaryBtnCls, smallBtnCls } from "./ui";
import { t } from "../lib/i18n";

export interface ConfirmOptions {
  title: string;
  message?: ReactNode;
  confirmLabel?: string;
  cancelLabel?: string;
  danger?: boolean;
}

type ConfirmFn = (opts: ConfirmOptions) => Promise<boolean>;

const ConfirmContext = createContext<ConfirmFn>(async () => false);

/** App-wide replacement for window.confirm, styled like the rest of the app. */
export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<{ opts: ConfirmOptions; resolve: (ok: boolean) => void } | null>(null);
  const confirm = useCallback<ConfirmFn>(
    (opts) => new Promise<boolean>((resolve) => setState({ opts, resolve })),
    [],
  );
  const close = (ok: boolean) => {
    state?.resolve(ok);
    setState(null);
  };
  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      {state && (
        <Modal
          title={state.opts.title}
          size="sm"
          onClose={() => close(false)}
          footer={
            <>
              <button type="button" onClick={() => close(false)} className={smallBtnCls}>
                {state.opts.cancelLabel ?? t("取消")}
              </button>
              <button
                type="button"
                autoFocus
                onClick={() => close(true)}
                className={state.opts.danger ? dangerBtnCls : primaryBtnCls}
              >
                {state.opts.confirmLabel ?? t("确定")}
              </button>
            </>
          }
        >
          {state.opts.message && (
            <p className="text-[13px] leading-relaxed text-muted">{state.opts.message}</p>
          )}
        </Modal>
      )}
    </ConfirmContext.Provider>
  );
}

export function useConfirm(): ConfirmFn {
  return useContext(ConfirmContext);
}
