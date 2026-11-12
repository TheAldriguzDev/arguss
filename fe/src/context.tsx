import { createContext } from "react";
import type { PublicUser } from "./types/accounts";
export const Auth = createContext<{
  user: PublicUser | null;
  setUser: (u: PublicUser | null) => void;
}>({ user: null, setUser: () => {} });
export const Toast = createContext<(s: string) => void>(() => {});
