import React from "react";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { StatsCardProps } from "@/types";

const StatsCard = ({ title, value, icon, helperText }: StatsCardProps) => {
  return (
    <Card className="animate-fade-in h-full">
      <CardHeader className="flex flex-row items-center justify-between pb-1 pt-3">
        <CardTitle className="text-sm font-medium text-muted-foreground">
          {title}
        </CardTitle>
        <div className="h-8 w-8 rounded-md bg-primary/10 flex items-center justify-center shadow-xs">
          {React.cloneElement(icon as React.ReactElement<{ className?: string }>, {
            className: "h-5 w-5 text-primary",
          })}
        </div>
      </CardHeader>
      <CardContent className="pt-0 pb-3">
        <div className="text-2xl font-bold tracking-tight">{value}</div>
        {/* always present (empty when unused) so every card, and its skeleton, has the same height */}
        <div className="h-4 mt-1 text-xs leading-4 text-muted-foreground">{helperText}</div>
      </CardContent>
    </Card>
  );
};

export default StatsCard;
