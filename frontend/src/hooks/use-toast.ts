import * as React from "react";

import type { ToastProps } from "@/components/ui/toast";

// A trimmed version of shadcn's toast store: the app shows one toast at a time (a new one
// replaces the current one) and closing it plays the exit animation. That's all it uses.
type ToasterToast = ToastProps & {
  id: string;
  title?: React.ReactNode;
  description?: React.ReactNode;
};

type Toast = Omit<ToasterToast, "id" | "open" | "onOpenChange">;

let current: ToasterToast[] = [];
let count = 0;
const listeners = new Set<(toasts: ToasterToast[]) => void>();

const publish = (toasts: ToasterToast[]) => {
  current = toasts;
  listeners.forEach((listener) => listener(toasts));
};

function toast(props: Toast) {
  publish([
    {
      ...props,
      id: String(++count),
      open: true,
      // Radix only calls this to close (close button, swipe, timeout)
      onOpenChange: () => publish(current.map((t) => ({ ...t, open: false }))),
    },
  ]);
}

function useToast() {
  const [toasts, setToasts] = React.useState(current);

  React.useEffect(() => {
    listeners.add(setToasts);
    return () => {
      listeners.delete(setToasts);
    };
  }, []);

  return { toasts, toast };
}

export { useToast, toast };
