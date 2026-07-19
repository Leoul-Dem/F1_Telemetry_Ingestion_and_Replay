#include <cmath>
#include <cstdint>
#include <exception>
#include <string>
#include <vector>
#include <chrono>
#include <stdexcept>


enum TireType {
    Soft,
    Medium,
    Hard,
    Intermediate,
};

struct Drivers {
    std::vector<std::int16_t> driver_number;
    std::vector<std::string> names;
    std::vector<std::float_t> x;
    std::vector<std::float_t> y;
    // std::vector<std::float_t> z;
    std::vector<std::int8_t> position;
    std::vector<std::int8_t> tire_age;
    std::vector<TireType> tire_type;
    std::vector<std::float_t> interval;
    std::vector<bool> is_retired;
    
    void reserve(size_t n){
        try{
            driver_number.reserve(n);
            names.reserve(n);
            x.reserve(n);
            y.reserve(n);
            // z.reserve(n);
            position.reserve(n);
            tire_age.reserve(n);
            tire_type.reserve(n);
            interval.reserve(n);
            is_retired.reserve(n);
        }catch(std::exception &e){
            throw std::runtime_error("Failed to reserve memory for drivers");
        }
    }
};

struct Stats{
    std::vector<std::int16_t> driver_number;
    std::vector<std::float_t> interval;
    std::vector<std::float_t> gap_to_leader;
    std::vector<std::int8_t> brake;
    std::vector<std::int8_t> throttle;
    std::vector<std::int8_t> n_gear;
    std::vector<std::int16_t> rpm;
    std::vector<std::int16_t> speed;
    std::vector<std::int8_t> tire_age;
    std::vector<TireType> tire_type;

    void reserve(size_t n){
        try{
            driver_number.reserve(n);
            interval.reserve(n);
            gap_to_leader.reserve(n);
            brake.reserve(n);
            throttle.reserve(n);
            n_gear.reserve(n);
            rpm.reserve(n);
            speed.reserve(n);
            tire_age.reserve(n);
            tire_type.reserve(n);
        }catch(std::exception &e){
            throw std::runtime_error("Failed to reserve memory for stats");
        }        
    }
};

class GameState {
    Drivers drivers;
    Stats stats;
    std::chrono::time_point<std::chrono::system_clock> current_time;
    std::chrono::time_point<std::chrono::system_clock> start_time;
    std::chrono::time_point<std::chrono::system_clock> end_time;

    void tick(){
        
    }
    
public:
    GameState(size_t num_drivers):
        drivers(),
        stats(),
        current_time(std::chrono::system_clock::now()),
        start_time(std::chrono::system_clock::now()),
        end_time(std::chrono::system_clock::now())
    {
        try{
            drivers.reserve(num_drivers);
            stats.reserve(4);
        }catch(std::exception &e){
            throw e;
        } 
    }

    void run(){
        
    }
};