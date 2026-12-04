import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";

export interface Command {
  id: string;
  group: string;
  label: string;
  hint?: string;
  icon?: ReactNode;
  keywords?: string[];
  perform: () => void;
}

interface RegistryValue {
  commands: Command[];
  register: (cmds: Command[]) => () => void;
}

const CommandsContext = createContext<RegistryValue | null>(null);

function collectCommands(sources: Map<symbol, Command[]>): Command[] {
  const all: Command[] = [];
  const seen = new Set<string>();
  for (const list of sources.values()) {
    for (const c of list) {
      if (seen.has(c.id)) continue;
      seen.add(c.id);
      all.push(c);
    }
  }
  return all;
}

export function CommandsProvider({ children }: { children: ReactNode }) {
  const [commands, setCommands] = useState<Command[]>([]);
  const sources = useRef<Map<symbol, Command[]>>(new Map());

  const register = useCallback((cmds: Command[]) => {
    const key = Symbol();
    sources.current.set(key, cmds);
    setCommands(collectCommands(sources.current));
    return () => {
      sources.current.delete(key);
      setCommands(collectCommands(sources.current));
    };
  }, []);

  const value = useMemo(() => ({ commands, register }), [commands, register]);

  return (
    <CommandsContext.Provider value={value}>
      {children}
    </CommandsContext.Provider>
  );
}

// oxlint-disable-next-line react/only-export-components
export function useCommands(): RegistryValue {
  const ctx = useContext(CommandsContext);
  if (!ctx) throw new Error("useCommands must be used inside CommandsProvider");
  return ctx;
}

// oxlint-disable-next-line react/only-export-components
export function useRegisterCommands(commands: Command[]) {
  const { register } = useCommands();
  useEffect(() => register(commands), [commands, register]);
}
