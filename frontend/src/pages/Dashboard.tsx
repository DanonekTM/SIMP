import { useEffect, useState, lazy, Suspense } from "react";
import StatsCard from "@/components/Dashboard/StatsCard";
import { Skeleton } from "@/components/ui/skeleton";
// Lazy load heavy components
const ViewsChart = lazy(() => import("@/components/Dashboard/ViewsChart"));
const RecentCountries = lazy(
  () => import("@/components/Dashboard/RecentCountries")
);
const RecentViewsTable = lazy(
  () => import("@/components/Dashboard/RecentViewsTable")
);
import RecentViewsTableSkeleton from "@/components/Dashboard/RecentViewsTableSkeleton";
import { BarChart, Image, Lock, Gauge } from "lucide-react";
import {
  getViewsData,
  getDiskUsage,
  getCountryViews,
  getDashboardStats,
} from "@/services/api";
import {
  ViewsData,
  DiskUsage as DiskUsageType,
  DashboardStats as DashboardStatsType,
  CountryViews as CountryViewsType,
} from "@/types";
import StatsCardSkeleton from "@/components/Dashboard/StatsCardSkeleton";
import RecentCountriesSkeleton from "@/components/Dashboard/RecentCountriesSkeleton";

// Add a formatter function to display file sizes with appropriate units
const formatFileSize = (bytes: number): string => {
  if (bytes === 0) return "0 Bytes";

  const k = 1024;
  const sizes = ["Bytes", "KB", "MB", "GB", "TB"];
  const i = Math.floor(Math.log(bytes) / Math.log(k));

  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + " " + sizes[i];
};

const Dashboard = () => {
  const [isLoading, setIsLoading] = useState(true);
  const [stats, setStats] = useState<DashboardStatsType>({
    total_images: 0,
    private_images: 0,
    total_views: 0,
  });
  const [diskUsage, setDiskUsage] = useState<DiskUsageType>({
    used: 0,
    total: 0,
    percentage: 0,
  });
  const [viewsData, setViewsData] = useState<ViewsData[]>([]);
  const [countryViews, setCountryViews] = useState<CountryViewsType[]>([]);

  useEffect(() => {
    const fetchData = async () => {
      // Every request falls back to empty data on its own, so this can't fail as a whole
      try {
        setIsLoading(true);

        const [dashboardStats, viewsData, diskUsage, countryViews] =
          await Promise.all([
            getDashboardStats().catch((e) => {
              console.error("Error fetching dashboard stats:", e);
              return {
                total_images: 0,
                private_images: 0,
                total_views: 0,
              } as DashboardStatsType;
            }),
            getViewsData().catch((e) => {
              console.error("Error fetching views data:", e);
              return [] as ViewsData[];
            }),
            getDiskUsage().catch((e) => {
              console.error("Error fetching disk usage:", e);
              return { used: 0, total: 0, percentage: 0 } as DiskUsageType;
            }),
            getCountryViews().catch((e) => {
              console.error("Error fetching country views:", e);
              return [];
            }),
          ]);

        setStats(dashboardStats);
        setDiskUsage(diskUsage);
        setViewsData(viewsData);
        setCountryViews(countryViews);
      } finally {
        setIsLoading(false);
      }
    };

    fetchData();
  }, []);

  // One layout for both states: every section keeps the same size while it loads,
  // so nothing below it jumps when the data arrives.
  const cards = [
    { title: "Total Views", value: stats.total_views.toLocaleString(), icon: <BarChart /> },
    { title: "Images Hosted", value: stats.total_images.toLocaleString(), icon: <Image /> },
    { title: "Private Images", value: stats.private_images.toLocaleString(), icon: <Lock /> },
    {
      title: "Disk Usage",
      value: `${diskUsage.percentage.toFixed(1)}%`,
      icon: <Gauge />,
      helperText: `${formatFileSize(diskUsage.used * 1024 * 1024 * 1024)} of ${formatFileSize(
        diskUsage.total * 1024 * 1024 * 1024
      )}`,
    },
  ];

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-3xl font-bold tracking-tight">Dashboard</h1>
        <p className="text-muted-foreground">See your statistics at a glance</p>
      </div>

      <div className="grid gap-4 grid-cols-1 sm:grid-cols-2 lg:grid-cols-4">
        {cards.map((card) =>
          isLoading ? <StatsCardSkeleton key={card.title} /> : <StatsCard key={card.title} {...card} />
        )}
      </div>

      <div className="grid gap-6">
        <div className="col-span-full overflow-x-auto pb-2">
          <Suspense fallback={<Skeleton className="h-[350px] w-full" />}>
            <ViewsChart data={viewsData} isLoading={isLoading} />
          </Suspense>
        </div>
        <div className="col-span-full overflow-x-auto pb-2">
          {/* fetches its own data, so it can start right away */}
          <Suspense fallback={<RecentViewsTableSkeleton />}>
            <RecentViewsTable />
          </Suspense>
        </div>
        <div className="col-span-full">
          {isLoading ? (
            <RecentCountriesSkeleton />
          ) : (
            <Suspense fallback={<RecentCountriesSkeleton />}>
              <RecentCountries data={countryViews} />
            </Suspense>
          )}
        </div>
      </div>
    </div>
  );
};

export default Dashboard;
