import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { CountryViews } from "@/types";
import { FlagIcon } from "@/components/common/FlagIcon";
import { cn } from "@/lib/utils";

// Custom progress component that fills from right to left
const ReverseProgress = ({
  value,
  className,
}: {
  value: number;
  className?: string;
}) => (
  <div
    className={cn(
      "relative h-2 w-full overflow-hidden rounded-full bg-secondary",
      className
    )}
  >
    <div
      className="h-full bg-primary absolute right-0 rounded-full transition-all"
      style={{ width: `${value}%` }}
    />
  </div>
);

interface RecentCountriesProps {
  data: CountryViews[];
}

const RecentCountries = ({ data: countryViews }: RecentCountriesProps) => {

  return (
    <Card className="animate-fade-in w-full">
      <CardHeader className="pb-2">
        <CardTitle>Views by Country</CardTitle>
        <CardDescription>Top countries by view count</CardDescription>
      </CardHeader>
      <CardContent className="p-3 sm:p-6">
        {/* fixed height (about 6 countries, the rest scrolls) so the card never changes size */}
        <div className="h-72 w-full overflow-y-auto">
          {countryViews.length === 0 ? (
            <p className="text-muted-foreground text-center py-6">
              No country data available
            </p>
          ) : (
            <div className="space-y-4 w-full">
              {countryViews.map((country) => (
                <div key={country.code} className="w-full">
                  <div className="flex items-center gap-2 w-full mb-2 pr-1">
                    <div className="shrink-0">
                      <FlagIcon countryCode={country.code} countryName={country.country} />
                    </div>

                    <div className="flex-1 min-w-0">
                      <div className="flex items-center gap-2">
                        <div className="flex-1 relative min-w-[100px]">
                          <ReverseProgress value={country.percentage} />
                        </div>
                        <div className="text-xs text-muted-foreground whitespace-nowrap shrink-0">
                          {country.views.toLocaleString()} (
                          {country.percentage.toFixed(1)}%)
                        </div>
                      </div>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
};

export default RecentCountries;
