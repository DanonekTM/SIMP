import React from "react";
import Navbar from "./Navbar";
import Footer from "./Footer";
import { Outlet } from "react-router-dom";

const MainLayout: React.FC = () => {
  return (
    <div className="flex flex-col min-h-screen bg-background">
      <Navbar />
      <main className="container py-6 grow">
        <Outlet />
      </main>
      <Footer />
    </div>
  );
};

export default MainLayout;
