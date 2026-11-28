/**
 * Performs get request to an API url. The caller function must always check the status from the api response JSON.
 * @param url API URL to perform request to
 * @param maxRetries Maximum number of retries utill a valid response is available. Defaults to 10.
 * @returns A JSON response
 */
export async function performApiGetRequest(url, maxRetries = 10) {
    for (let attempt = 1; attempt <= maxRetries; attempt++) {

        try {
            const response = await fetch(url, {
                signal: AbortSignal.timeout(60000)
            });

            if (!response.ok) {
                throw new Error(`HTTP error! Status: ${response.status}`);
            }

            const data = await response.json();

            return data;
            
        } catch (error) {
            if (attempt === maxRetries) {
                return null;
            }

            await new Promise(resolve => setTimeout(resolve, 1000));
        }
    }
}

export const DateUtils = {
    /**
     * 1. Converts a string 'YYYY-MM-DD' into a local Date object
     */
    stringToDate: (dateString) => {
        const [year, month, day] = dateString.split('-');
        return new Date(year, month - 1, day);
    },

    /**
     * 2. Converts a Date object into a string 'YYYY-MM-DD'
     */
    dateToString: (dateObj) => {
        const year = dateObj.getFullYear();
        const month = String(dateObj.getMonth() + 1).padStart(2, '0');
        const day = String(dateObj.getDate()).padStart(2, '0');

        return `${year}-${month}-${day}`;
    },

    /**
     * 3. Adds/Subtracts months from a Date object
     * @param {Date} dateObj - The starting date
     * @param {number} months - Positive to add, negative to subtract
     */
    addMonths: (dateObj, months) => {
        const newDate = new Date(dateObj);
        newDate.setMonth(newDate.getMonth() + months);
        return newDate;
    },

    /**
     * 4. Adds/Subtracts days from a Date object
     * @param {Date} dateObj - The starting date
     * @param {number} days - Positive to add, negative to subtract
     */
    addDays: (dateObj, days) => {
        const newDate = new Date(dateObj);
        newDate.setDate(newDate.getDate() + days);
        return newDate;
    },

    /**
     * 5. Converts a string 'YYYY-MM' into a Date object (First day of the month)
     */
    monthStringToDate: (monthString) => {
        const [year, month] = monthString.split('-');
        return new Date(year, month - 1, 1);
    },

    /**
     * 6. Converts a Date object into a string 'YYYY-MM'
     */
    dateToMonthString: (dateObj) => {
        const year = dateObj.getFullYear();
        const month = String(dateObj.getMonth() + 1).padStart(2, '0');

        return `${year}-${month}`;
    }
};
