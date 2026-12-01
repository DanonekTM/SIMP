import * as React from "react";
import * as RechartsPrimitive from "recharts";

import { cn } from "@/lib/utils";

// Trimmed from shadcn/ui's chart.tsx to what ViewsChart uses: a container and a tooltip with a
// line indicator. Themes, legends, icons and formatters can be brought back with
// `npx shadcn add chart` when another chart needs them.
export type ChartConfig = Record<string, { label: string; color: string }>;

const ChartConfigContext = React.createContext<ChartConfig>({});

const ChartContainer = ({
  config,
  className,
  children,
}: {
  config: ChartConfig;
  className?: string;
  children: React.ComponentProps<typeof RechartsPrimitive.ResponsiveContainer>["children"];
}) => (
  <ChartConfigContext.Provider value={config}>
    <div
      className={cn(
        "flex aspect-video justify-center text-xs [&_.recharts-cartesian-axis-tick_text]:fill-muted-foreground [&_.recharts-cartesian-grid_line[stroke='#ccc']]:stroke-border/50 [&_.recharts-curve.recharts-tooltip-cursor]:stroke-border [&_.recharts-dot[stroke='#fff']]:stroke-transparent [&_.recharts-layer]:outline-hidden [&_.recharts-surface]:outline-hidden",
        className
      )}
    >
      <RechartsPrimitive.ResponsiveContainer>{children}</RechartsPrimitive.ResponsiveContainer>
    </div>
  </ChartConfigContext.Provider>
);

const ChartTooltip = RechartsPrimitive.Tooltip;

// The hovered x value (the date) above "<series label>   <value>", with a coloured bar per series.
const ChartTooltipContent = ({
  active,
  payload,
  label,
}: Partial<RechartsPrimitive.TooltipContentProps>) => {
  const config = React.useContext(ChartConfigContext);
  if (!active) return null;

  return (
    <div className="grid min-w-[8rem] items-start gap-1.5 rounded-lg border border-border/50 bg-background px-2.5 py-1.5 text-xs shadow-xl">
      {payload!.map((item) => {
        const series = config[String(item.dataKey)];
        return (
          <div key={String(item.dataKey)} className="flex w-full items-stretch gap-2">
            <div className="w-1 shrink-0 rounded-[2px]" style={{ background: series.color }} />
            <div className="flex flex-1 items-end justify-between leading-none">
              <div className="grid gap-1.5">
                <div className="font-medium">{label}</div>
                <span className="text-muted-foreground">{series.label}</span>
              </div>
              <span className="font-mono font-medium tabular-nums text-foreground">
                {Number(item.value).toLocaleString()}
              </span>
            </div>
          </div>
        );
      })}
    </div>
  );
};

export { ChartContainer, ChartTooltip, ChartTooltipContent };
