import { ThemeProvider } from "@/context/ThemeContext";
import { AuthProvider } from "@/context/AuthContext";
import { Toaster } from "@/components/ui/toaster";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  BrowserRouter,
  Routes,
  Route,
  Navigate,
  useLocation,
  useParams,
} from "react-router-dom";
import { getPageTitle } from "@/lib/seo";
import { useEffect, lazy, Suspense } from "react";
import { useAuth } from "@/context/AuthContext";

// Layouts
import MainLayout from "@/components/Layout/MainLayout";

// Pages - Use lazy loading for code splitting
const Login = lazy(() => import("@/pages/Login"));
const Dashboard = lazy(() => import("@/pages/Dashboard"));
const Images = lazy(() => import("@/pages/Images"));
const ImageDetails = lazy(() => import("@/pages/ImageDetails"));
const NotFound = lazy(() => import("@/pages/NotFound"));

// Loading fallback
const LoadingFallback = () => (
  <div className="flex items-center justify-center min-h-screen">
    <div className="h-8 w-8 animate-spin rounded-full border-4 border-primary border-t-transparent"></div>
  </div>
);

const queryClient = new QueryClient();

// Protected Route wrapper
const ProtectedRoute = ({ children }: { children: React.ReactNode }) => {
  const { isAuthenticated, isLoading } = useAuth();
  const location = useLocation();

  if (isLoading) {
    return <LoadingFallback />;
  }

  if (!isAuthenticated) {
    return <Navigate to="/" state={{ from: location }} replace />;
  }

  return <>{children}</>;
};

// Public Route wrapper (accessible only when not authenticated)
const PublicRoute = ({ children }: { children: React.ReactNode }) => {
  const { isAuthenticated, isLoading } = useAuth();

  if (isLoading) {
    return <LoadingFallback />;
  }

  if (isAuthenticated) {
    return <Navigate to="/dashboard" replace />;
  }

  return <>{children}</>;
};

// Navigate doesn't interpolate ":id", so /images/5 used to land on the literal /dashboard/images/:id
const ImageRedirect = () => {
  const { id } = useParams();
  return <Navigate to={`/dashboard/images/${id}`} replace />;
};

// Create a wrapper component to handle the base path
const AppRoutes = () => {
  const location = useLocation();
  const { isAuthenticated } = useAuth();

  useEffect(() => {
    // Set page title based on current route
    const path = location.pathname;
    if (path === "/") {
      document.title = getPageTitle(isAuthenticated ? "Dashboard" : "Login");
    } else if (path === "/dashboard") {
      document.title = getPageTitle("Dashboard");
    } else if (path === "/dashboard/images") {
      document.title = getPageTitle("Images");
    } else if (path === "/dashboard/files") {
      document.title = getPageTitle("Files");
    } else if (path.startsWith("/dashboard/images/")) {
      document.title = getPageTitle("Image Details");
    } else {
      document.title = getPageTitle("Page Not Found");
    }
  }, [location.pathname, isAuthenticated]);

  return (
    <Suspense fallback={<LoadingFallback />}>
      <Routes>
        {/* Public routes (only accessible when not authenticated) */}
        <Route
          path="/"
          element={
            <PublicRoute>
              <Login />
            </PublicRoute>
          }
        />

        {/* Protected routes (require authentication) */}
        <Route
          path="/dashboard"
          element={
            <ProtectedRoute>
              <MainLayout />
            </ProtectedRoute>
          }
        >
          <Route index element={<Dashboard />} />
          <Route path="images" element={<Images />} />
          <Route path="files" element={<Images scope="file" />} />
          <Route path="images/:id" element={<ImageDetails />} />
        </Route>

        {/* Redirect /images to /dashboard/images */}
        <Route
          path="/images"
          element={
            <ProtectedRoute>
              <Navigate to="/dashboard/images" replace />
            </ProtectedRoute>
          }
        />
        <Route
          path="/images/:id"
          element={
            <ProtectedRoute>
              <ImageRedirect />
            </ProtectedRoute>
          }
        />

        {/* Catch all route */}
        <Route path="*" element={<NotFound />} />
      </Routes>
    </Suspense>
  );
};

const App = () => (
  <QueryClientProvider client={queryClient}>
    <BrowserRouter basename="/admin">
      <ThemeProvider>
        <AuthProvider>
          <AppRoutes />
          <Toaster />
        </AuthProvider>
      </ThemeProvider>
    </BrowserRouter>
  </QueryClientProvider>
);

export default App;
